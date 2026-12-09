/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Finance detail/export (AS-00000062): cashier-grade data reconciled against
// the WeChat merchant bill. All dates are Asia/Shanghai (UTC+8, no DST); both
// boundary days are inclusive. Period attribution uses the WeChat paid_at
// time (= top_ups.complete_time for settled rows). Internal aggregation is in
// quota units; dollar conversion happens only at emit time.
const (
	financeAssetNo     = "AS-00000062"
	financePayDBPath   = "/data/pay-orders.db"
	financeQuotaPerUsd = 500000.0
)

var financeCST = time.FixedZone("Asia/Shanghai", 8*3600)

// 两条口径公式备注（页面与导出共用）：
// 公式一 = 账期恒等式（期末额度=总资产口径）
// 公式二 = 钱包勾稽（可用余额与账本的桥）
const financeNoteIdentity = "公式一（账期恒等式）：期初额度+充值入账+邀请所得+被邀请奖励+兑换码+签到+调整+未捕获残差−消费−退款=期末额度；期末额度=账户总资产（余额+佣金池），佣金划转属内部转移、不入账"
const financeNoteWallet = "公式二（钱包勾稽）：可用余额(钱包)=期末额度−邀请佣金未提现+期后佣金所得（=当前余额−期后余额变动，恒≥0）。佣金两列均为期末口径估算（假设期后无划转）：未提现=池(现在)−期后所得（钳0）、提现到账=aff_history(期末)−未提现(期末)；账期覆盖到今天时与钱包实测/当前池分毫不差——不等即账本有漏"

type financeRecharge struct {
	Id            *int64  `json:"id"`
	TradeNo       string  `json:"trade_no"`
	WxTradeNo     string  `json:"wx_trade_no"`
	UserId        *int    `json:"user_id"`
	PaidAt        string  `json:"paid_at"`
	CreditAt      string  `json:"credit_at"`
	Money         float64 `json:"money"`
	Currency      string  `json:"currency"`
	Amount        *float64 `json:"amount"`
	PaymentMethod string  `json:"payment_method"`
	Note          string  `json:"note"`
}

type financeAccount struct {
	UserId   int     `json:"user_id"`
	Username string  `json:"username"`
	Opening  float64 `json:"opening"`
	Recharge float64 `json:"recharge"`
	Refund   float64 `json:"refund"`
	Consume  float64 `json:"consume"`
	Invite   float64 `json:"invite"`
	AffPend  float64 `json:"aff_pending"`
	Invitee    float64 `json:"invitee_grant"`
	InvWithd  float64 `json:"invite_withdraw"`
	Redeem   float64 `json:"redeem"`
	Checkin  float64 `json:"checkin"`
	Adjust   float64 `json:"adjust"`
	Residual float64 `json:"residual"`
	Closing  float64 `json:"closing"`
	Wallet   float64 `json:"wallet"`
}

type financeDetail struct {
	Start      string            `json:"start"`
	End        string            `json:"end"`
	PayOK      bool              `json:"pay_ok"`
	RefundNote string            `json:"refund_note"`
	Recharges  []financeRecharge `json:"recharges"`
	Accounts   []financeAccount  `json:"accounts"`
}

type financeTopupRow struct {
	Id            int64   `json:"id"`
	UserId        int     `json:"user_id"`
	TradeNo       string  `json:"trade_no"`
	Amount        int64   `json:"amount"`
	CompleteTime  int64   `json:"complete_time"`
	PaymentMethod string  `json:"payment_method"`
}

type financeOrderRow struct {
	OutTradeNo string  `json:"out_trade_no"`
	Status     int     `json:"status"`
	MoneyCents *int64  `json:"money_cents"`
	TradeNo    *string `json:"trade_no"`
	PaidAt     *int64  `json:"paid_at"`
	CreatedAt  int64   `json:"created_at"`
}

type financeConsumeRow struct {
	UserId    int   `json:"user_id"`
	CreatedAt int64 `json:"created_at"`
	Quota     int64 `json:"quota"`
}

type financeGiftRow struct {
	UserId  int   `json:"user_id"`
	Quota   int64 `json:"quota"`
	TimeSec int64 `json:"t"`
}

func financeParseRange(c *gin.Context) (int64, int64, string, string, bool) {
	parseDay := func(s string) (time.Time, bool) {
		t, err := time.ParseInLocation("2006-01-02", s, financeCST)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	startS := c.Query("start")
	endS := c.Query("end")
	st, ok1 := parseDay(startS)
	ed, ok2 := parseDay(endS)
	if !ok1 || !ok2 || st.After(ed) {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "参数 start/end 需为 YYYY-MM-DD 且 start ≤ end"})
		return 0, 0, "", "", false
	}
	return st.Unix(), ed.AddDate(0, 0, 1).Unix(), startS, endS, true
}

func financeFmt(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).In(financeCST).Format("2006-01-02 15:04:05")
}

func financeUsd(quota float64) float64 {
	return quota / financeQuotaPerUsd
}

func financeOpenPayDB() (*gorm.DB, bool) {
	payDB, err := gorm.Open(sqlite.Open("file:"+financePayDBPath+"?mode=ro"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, false
	}
	return payDB, true
}

func financeAssemble(startSec, endSec int64, startS, endS string, scopeUID int) *financeDetail {
	detail := &financeDetail{Start: startS, End: endS}
	detail.Recharges = []financeRecharge{}
	detail.Accounts = []financeAccount{}
	payDB, payOK := financeOpenPayDB()
	detail.PayOK = payOK
	selfOnly := scopeUID > 0
	keepUser := func(uid int) bool { return !selfOnly || uid == scopeUID }

	// W-model 账本：总资产 W = users.quota + users.aff_quota（余额 + 佣金池）。
	// 带时间戳的 W 变动全部可枚举：充值、消费、兑换码、签到、管理员调整、
	// 邀请奖励（被邀侧入余额、邀请人佣金入池）、root 建号初始额度。
	// 唯一无记录的变动是 aff 划转（TransferAffQuotaToQuota 把 aff_quota 挪进
	// quota 且不写日志）——它是 W 的内部转移，W 不变，因此不入账。
	// 期初 = 建号 0 起对 start 之前全部变动正向累加；期末 = W(now) − end 起变动。
	// 恒等式：期初+充值+邀请+被邀+兑换码+签到+调整+残差−消费−退款 = 期末；
	// 调整 = 账期内真实管理员操作（审计日志 + 建号初始额度），残差单列展示。
	const (
		winBefore = 0 // t <  startSec
		winIn     = 1 // startSec <= t < endSec
		winAfter  = 2 // t >= endSec
	)
	bucket := func(t int64) int {
		switch {
		case t < startSec:
			return winBefore
		case t < endSec:
			return winIn
		default:
			return winAfter
		}
	}
	type ledger struct{ b, i, a int64 }
	ledgerAdd := func(l *ledger, w int, v int64) {
		switch w {
		case winBefore:
			l.b += v
		case winIn:
			l.i += v
		default:
			l.a += v
		}
	}
	type wsrc struct {
		consume, topup, redeem, checkin, adjust, invite, invitee, setup ledger
	}
	src := map[int]*wsrc{}
	srcOf := func(uid int) *wsrc {
		s, ok := src[uid]
		if !ok {
			s = &wsrc{}
			src[uid] = s
		}
		return s
	}

	// settled recharges (recharges sheet; also the topup side of the ledger)
	var topupsAll []financeTopupRow
	if err := model.DB.Raw(`
		SELECT id, user_id, trade_no, amount, complete_time, payment_method
		FROM top_ups WHERE status = 'success'
		ORDER BY complete_time, id`).Scan(&topupsAll).Error; err != nil {
		common.SysError("finance detail topups: " + err.Error())
	}
	var topups []financeTopupRow
	for _, t := range topupsAll {
		if !keepUser(t.UserId) {
			continue
		}
		if t.CompleteTime >= startSec && t.CompleteTime < endSec {
			topups = append(topups, t)
		}
		ledgerAdd(&srcOf(t.UserId).topup, bucket(t.CompleteTime), int64(float64(t.Amount)*financeQuotaPerUsd))
	}
	tradeSet := map[string]bool{}
	for _, t := range topups {
		tradeSet[t.TradeNo] = true
	}
	ordersByTrade := map[string]*financeOrderRow{}
	if payOK {
		var orders []financeOrderRow
		if err := payDB.Raw(`SELECT out_trade_no, status, money_cents, trade_no, paid_at, created_at FROM orders`).Scan(&orders).Error; err == nil {
			for i := range orders {
				ordersByTrade[orders[i].OutTradeNo] = &orders[i]
			}
		} else {
			payOK = false
			detail.PayOK = false
		}
	}

	// consumption / check-in / redemption
	var consumeRows []financeConsumeRow
	_ = model.DB.Raw(`SELECT user_id, created_at, quota FROM logs WHERE type = 2`).Scan(&consumeRows).Error
	for _, r := range consumeRows {
		if keepUser(r.UserId) {
			ledgerAdd(&srcOf(r.UserId).consume, bucket(r.CreatedAt), -r.Quota)
		}
	}
	var checkinRows []financeGiftRow
	_ = model.DB.Raw(`SELECT user_id, quota_awarded AS quota, created_at AS time_sec FROM checkins`).Scan(&checkinRows).Error
	for _, g := range checkinRows {
		if keepUser(g.UserId) {
			ledgerAdd(&srcOf(g.UserId).checkin, bucket(g.TimeSec), g.Quota)
		}
	}
	var redeemRows []financeGiftRow
	_ = model.DB.Raw(`SELECT used_user_id AS user_id, quota, redeemed_time AS time_sec FROM redemptions WHERE used_user_id > 0`).Scan(&redeemRows).Error
	for _, g := range redeemRows {
		if keepUser(g.UserId) {
			ledgerAdd(&srcOf(g.UserId).redeem, bucket(g.TimeSec), g.Quota)
		}
	}

	// admin quota adjustments (audit trail), attributed to the target user;
	// rows whose target user no longer exists carry no balance anchor
	type auditRow struct {
		Id        int64  `json:"id"`
		UserId    int    `json:"user_id"`
		Action    string `json:"action"`
		Content   string `json:"content"`
		CreatedAt int64  `json:"created_at"`
		Other     string `json:"other"`
	}
	var audits []auditRow
	_ = model.DB.Raw(`SELECT id, user_id, action, content, created_at, other FROM audit_logs WHERE action LIKE 'user.quota%' ORDER BY created_at, id`).Scan(&audits).Error
	parseAdjust := func(a auditRow) (int, int64, bool) {
		var o struct {
			Op struct {
				Params struct {
					From         int64 `json:"from"`
					To           int64 `json:"to"`
					TargetUserID int   `json:"target_user_id"`
				} `json:"params"`
			} `json:"op"`
		}
		if err := common.Unmarshal([]byte(a.Other), &o); err == nil && (o.Op.Params.To != 0 || o.Op.Params.From != 0) {
			uid := o.Op.Params.TargetUserID
			if uid == 0 {
				uid = a.UserId
			}
			return uid, o.Op.Params.To - o.Op.Params.From, true
		}
		re := regexp.MustCompile(`-?\d+`)
		if nums := re.FindAllString(a.Content, -1); len(nums) > 0 {
			if v, err := strconv.ParseInt(nums[len(nums)-1], 10, 64); err == nil && strings.Contains(a.Content, "Increased") {
				return a.UserId, v, true
			}
		}
		return a.UserId, 0, false
	}
	for _, a := range audits {
		if uid, d, ok := parseAdjust(a); ok && d != 0 && keepUser(uid) {
			ledgerAdd(&srcOf(uid).adjust, bucket(a.CreatedAt), d)
		}
	}

	// invitation rewards, both credited at the invitee's created_at:
	// invitee bonus lands in quota, inviter commission in the aff pool.
	// Rate eras: $2 (1M quota) before 2026-12-05, current option values since.
	inviteRate, inviterRate := int64(1000000), int64(1000000)
	var optVal string
	_ = model.DB.Raw(`SELECT value FROM options WHERE key = 'QuotaForInvitee'`).Scan(&optVal).Error
	if v, err := strconv.ParseInt(strings.TrimSpace(optVal), 10, 64); err == nil && v > 0 {
		inviteRate = v
	}
	optVal = ""
	_ = model.DB.Raw(`SELECT value FROM options WHERE key = 'QuotaForInviter'`).Scan(&optVal).Error
	if v, err := strconv.ParseInt(strings.TrimSpace(optVal), 10, 64); err == nil && v > 0 {
		inviterRate = v
	}
	const rateBoundary = int64(1796467200) // 2026-12-05 00:00 +08:00 — rate changed 2 -> 20
	type inviteeRow struct {
		Id        int   `json:"id"`
		InviterId int   `json:"inviter_id"`
		CreatedAt int64 `json:"created_at"`
	}
	var invitees []inviteeRow
	_ = model.DB.Raw(`SELECT id, inviter_id, created_at FROM users WHERE inviter_id > 0 AND deleted_at IS NULL`).Scan(&invitees).Error
	for _, iv := range invitees {
		w := bucket(iv.CreatedAt)
		if iv.InviterId != iv.Id && keepUser(iv.InviterId) {
			rate := inviterRate
			if iv.CreatedAt < rateBoundary {
				rate = 1000000
			}
			ledgerAdd(&srcOf(iv.InviterId).invite, w, rate)
		}
		if keepUser(iv.Id) {
			rate := inviteRate
			if iv.CreatedAt < rateBoundary {
				rate = 1000000
			}
			ledgerAdd(&srcOf(iv.Id).invitee, w, rate)
		}
	}

	// balance snapshot (quota + aff pool + cumulative commission)
	type balRow struct {
		Id        int    `json:"id"`
		Username  string `json:"username"`
		Quota     int64  `json:"quota"`
		AffQuota  int64  `json:"aff_quota"`
		AffHist   int64  `json:"aff_hist"`
		CreatedAt int64  `json:"created_at"`
	}
	var users []balRow
	_ = model.DB.Raw(`SELECT id, username, quota, aff_quota, aff_history AS aff_hist, created_at FROM users`).Scan(&users)
	userOf := make(map[int]*balRow, len(users))
	for i := range users {
		userOf[users[i].Id] = &users[i]
	}
	// root 建号初始额度：controller/setup.go 固定写入 Quota=100000000，无日志
	if u1, ok := userOf[1]; ok && keepUser(1) {
		ledgerAdd(&srcOf(1).setup, bucket(u1.CreatedAt), 100000000)
	}

	// recharges sheet rows
	for _, t := range topups {
		paidAt := t.CompleteTime
		cents := int64(0)
		wxNo := ""
		if ordersByTrade[t.TradeNo] != nil {
			o := ordersByTrade[t.TradeNo]
			if o.PaidAt != nil {
				paidAt = *o.PaidAt
			}
			if o.MoneyCents != nil {
				cents = *o.MoneyCents
			}
			if o.TradeNo != nil {
				wxNo = *o.TradeNo
			}
		}
		note := ""
		if wxNo == "" && payOK {
			note = "待核对：支付网关侧无对应订单"
		}
		amount := float64(t.Amount)
		uid := t.UserId
		id := t.Id
		detail.Recharges = append(detail.Recharges, financeRecharge{
			Id: &id, TradeNo: t.TradeNo, WxTradeNo: wxNo, UserId: &uid,
			PaidAt: financeFmt(paidAt), CreditAt: financeFmt(t.CompleteTime),
			Money: float64(cents) / 100, Currency: "CNY", Amount: &amount,
			PaymentMethod: t.PaymentMethod, Note: note,
		})
	}
	if payOK && !selfOnly {
		// paid orders without a settled top_up row (kept, flagged)
		var orphans []*financeOrderRow
		for _, o := range ordersByTrade {
			if o.Status == 1 && !tradeSet[o.OutTradeNo] && o.PaidAt != nil && *o.PaidAt >= startSec && *o.PaidAt < endSec {
				orphans = append(orphans, o)
			}
		}
		slices.SortFunc(orphans, func(i, j *financeOrderRow) int { return int(*i.PaidAt - *j.PaidAt) })
		for _, o := range orphans {
			detail.Recharges = append(detail.Recharges, financeRecharge{
				TradeNo: o.OutTradeNo, WxTradeNo: *o.TradeNo,
				PaidAt: financeFmt(*o.PaidAt), Money: float64(*o.MoneyCents) / 100,
				Currency: "CNY", PaymentMethod: "wxpay",
				Note: "待核对：网关侧无对应充值记录（可能回调未达）",
			})
		}
	}

	// per-account rows: everyone with in-period ledger activity (or the
	// self-scope user), sorted by id; hard-deleted ids have no balance
	// anchor and are dropped
	ids := make([]int, 0, len(src))
	for uid, s := range src {
		inPeriod := s.consume.i + s.topup.i + s.redeem.i + s.checkin.i + s.adjust.i + s.invite.i + s.invitee.i + s.setup.i
		if inPeriod != 0 {
			ids = append(ids, uid)
		}
	}
	if selfOnly {
		ids = append(ids, scopeUID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		u, ok := userOf[id]
		if !ok {
			continue
		}
		s := srcOf(id)
		wnow := u.Quota + u.AffQuota
		closingQuota := wnow - (s.consume.a + s.topup.a + s.redeem.a + s.checkin.a + s.adjust.a + s.invite.a + s.invitee.a + s.setup.a)
		// 可用余额（期末钱包）= 当前余额 − 期后余额侧变动净额。
		// 等价于 期末总资产 − 未提现(现在) + 期后佣金所得：佣金在期后落入池子的
		// 部分不应从历史期末中扣除（跨周期）；期后划转不可考，该值为其上界、恒 ≥ 0。
		// 账期覆盖到此刻时（期后无变动）它精确等于当前钱包余额——即账本自验。
		walletQuota := u.Quota - (s.topup.a + s.redeem.a + s.checkin.a + s.invitee.a + s.adjust.a + s.consume.a)
		// 佣金两列同为期末口径估算：aff_history 只在赚取时累加，aff_history(end)
		// = aff_history − 期后所得 精确可算；佣金池(end) 需假设期后无划转
		// （=池(现在) − 期后所得，钳 0）。账期覆盖到今天时两者 == 当前实值。
		earnedAfter := s.invite.a
		affPendEnd := u.AffQuota - earnedAfter
		if affPendEnd < 0 {
			affPendEnd = 0
		}
		invWithdEnd := u.AffHist - earnedAfter - affPendEnd
		if invWithdEnd < 0 {
			invWithdEnd = 0
		}
		before := s.consume.b + s.topup.b + s.redeem.b + s.checkin.b + s.adjust.b + s.invite.b + s.invitee.b + s.setup.b
		after := s.consume.a + s.topup.a + s.redeem.a + s.checkin.a + s.adjust.a + s.invite.a + s.invitee.a + s.setup.a
		trackedAll := before + s.consume.i + s.topup.i + s.redeem.i + s.checkin.i + s.adjust.i + s.invite.i + s.invitee.i + s.setup.i + after
		resid := wnow - trackedAll
		detail.Accounts = append(detail.Accounts, financeAccount{
			UserId: id, Username: u.Username,
			Opening: financeUsd(float64(before)),
			Closing: financeUsd(float64(closingQuota)),
			Recharge: financeUsd(float64(s.topup.i)),
			Invite:   financeUsd(float64(s.invite.i)),
			AffPend:  financeUsd(float64(affPendEnd)),
			Invitee:  financeUsd(float64(s.invitee.i)),
			InvWithd: financeUsd(float64(invWithdEnd)),
			Redeem:   financeUsd(float64(s.redeem.i)),
			Checkin:  financeUsd(float64(s.checkin.i)),
			Adjust:   financeUsd(float64(s.adjust.i + s.setup.i)),
			Residual: financeUsd(float64(resid)),
			Consume:  financeUsd(float64(-s.consume.i)),
			Refund:   0,
			Wallet:   financeUsd(float64(walletQuota)),
		})
	}
	return detail
}

func financeParseOr400(c *gin.Context) (int64, int64, string, string, bool) {
	return financeParseRange(c)
}

// financeScope 返回数据可见域：管理员(≥10)=0(全部)，普通用户=自己；未开启时 403
func financeScope(c *gin.Context) (int, bool) {
	// 侧边栏模块管理 → personal.finance 开关
	var cfg string
	model.DB.Raw(`SELECT value FROM options WHERE key = 'SidebarModulesAdmin'`).Scan(&cfg)
	if cfg != "" {
		var m map[string]struct {
			Enabled bool `json:"enabled"`
			Finance bool `json:"finance"`
		}
		if err := common.Unmarshal([]byte(cfg), &m); err == nil {
			if p, ok := m["personal"]; ok && !p.Finance {
				c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "财务明细功能未开启"})
				return 0, false
			}
		}
	}
	if c.GetInt("role") >= 10 {
		return 0, true
	}
	return c.GetInt("id"), true
}

// FinanceDetail serves GET /api/user/finance/detail?start=&end=
func FinanceDetail(c *gin.Context) {
	scopeUID, ok := financeScope(c)
	if !ok {
		return
	}
	startSec, endSec, startS, endS, ok := financeParseRange(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": financeAssemble(startSec, endSec, startS, endS, scopeUID)})
}

// ExportFinance serves GET /api/user/finance/export?start=&end=
func ExportFinance(c *gin.Context) {
	scopeUID, ok := financeScope(c)
	if !ok {
		return
	}
	startSec, endSec, startS, endS, ok := financeParseRange(c)
	if !ok {
		return
	}
	detail := financeAssemble(startSec, endSec, startS, endS, scopeUID)

	f := excelize.NewFile()
	sheetRecharge := "充值明细"
	sheetRefund := "退款明细"
	sheetAccount := "按账户汇总"
	sheetParam := c.Query("sheet")
	only := map[string]string{"recharges": sheetRecharge, "accounts": sheetAccount}
	want := func(name string) bool {
		if sheetParam == "" {
			return true
		}
		return only[sheetParam] == name
	}
	for _, sh := range []string{sheetRecharge, sheetRefund, sheetAccount} {
		if want(sh) {
			_, _ = f.NewSheet(sh)
		}
	}
	_ = f.DeleteSheet("Sheet1")

	numberStyle := func(sheet, col, code string) {
		style, err := f.NewStyle(&excelize.Style{CustomNumFmt: &code})
		if err == nil {
			_ = f.SetColStyle(sheet, col, style)
		}
	}
	textRow := func(sheet string, row int, cells []interface{}) {
		line, _ := excelize.CoordinatesToCellName(1, row)
		_ = f.SetSheetRow(sheet, line, &cells)
	}

	if want(sheetRecharge) {
		textRow(sheetRecharge, 1, []interface{}{"充值记录ID", "商户订单号", "微信支付交易号", "内部账户ID", "支付成功时间", "额度入账时间", "实付金额(CNY)", "币种", "到账额度($)", "支付方式", "备注"})
	}
	r := 2
	var totalCents, totalAmount float64
	for _, t := range detail.Recharges {
		id := interface{}("-")
		if t.Id != nil {
			id = *t.Id
		}
		uid := interface{}("-")
		if t.UserId != nil {
			uid = *t.UserId
		}
		amount := interface{}(nil)
		if t.Amount != nil {
			amount = *t.Amount
		}
		textRow(sheetRecharge, r, []interface{}{id, t.TradeNo, t.WxTradeNo, uid, t.PaidAt, t.CreditAt, t.Money, t.Currency, amount, t.PaymentMethod, t.Note})
		if t.Note == "" {
			totalCents += t.Money
			if t.Amount != nil {
				totalAmount += *t.Amount
			}
		}
		r++
	}
	if want(sheetRecharge) {
		textRow(sheetRecharge, r, []interface{}{"合计", "", "", "", "", "", totalCents, "CNY", totalAmount, "", ""})
		numberStyle(sheetRecharge, "G", "0.00")
		numberStyle(sheetRecharge, "I", "0.00")
	}

	if want(sheetRefund) {
		textRow(sheetRefund, 1, []interface{}{"退款单号", "微信退款单号", "原商户订单号", "退款成功时间", "退款金额(CNY)", "币种", "实际扣回额度($)"})
		textRow(sheetRefund, 2, []interface{}{"合计", "", "", "", 0.0, "CNY", 0.0})
	}

	if want(sheetAccount) {
		textRow(sheetAccount, 1, []interface{}{"内部账户ID", "期初额度($)", "充值入账($)", "邀请所得($)", "被邀请奖励($)", "兑换码($)", "签到($)", "调整($)", "未捕获残差($)", "消费($)", "退款扣回($)", "期末额度($)", "邀请佣金提现到账($)", "邀请佣金未提现($)", "可用余额(钱包)($)"})
	}
	r = 2
	for _, a := range detail.Accounts {
		textRow(sheetAccount, r, []interface{}{a.UserId, a.Opening, a.Recharge, a.Invite, a.Invitee, a.Redeem, a.Checkin, a.Adjust, a.Residual, a.Consume, a.Refund, a.Closing, a.InvWithd, a.AffPend, a.Wallet})
		r++
	}
	if want(sheetAccount) {
		sumOpening, sumRecharge, sumConsume, sumInvite, sumInvWithd, sumAffPend, sumInvitee, sumRedeem, sumCheckin, sumAdjust, sumResidual, sumClosing, sumWallet := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
		for _, a := range detail.Accounts {
			sumOpening += a.Opening
			sumRecharge += a.Recharge
			sumConsume += a.Consume
			sumInvite += a.Invite
			sumAffPend += a.AffPend
			sumInvWithd += a.InvWithd
			sumInvitee += a.Invitee
			sumRedeem += a.Redeem
			sumCheckin += a.Checkin
			sumAdjust += a.Adjust
			sumResidual += a.Residual
			sumClosing += a.Closing
			sumWallet += a.Wallet
		}
		textRow(sheetAccount, r, []interface{}{"合计", sumOpening, sumRecharge, sumInvite, sumInvitee, sumRedeem, sumCheckin, sumAdjust, sumResidual, sumConsume, 0.0, sumClosing, sumInvWithd, sumAffPend, sumWallet})
		r++
		textRow(sheetAccount, r, []interface{}{"备注：" + financeNoteIdentity})
		r++
		textRow(sheetAccount, r, []interface{}{"备注：" + financeNoteWallet})
		for col, code := range map[string]string{"B": "0.0000", "C": "0.00", "D": "0.00", "E": "0.00", "F": "0.00", "G": "0.00", "H": "0.0000", "I": "0.0000", "J": "0.0000", "K": "0.00", "L": "0.0000", "M": "0.00", "N": "0.00", "O": "0.00"} {
			numberStyle(sheetAccount, col, code)
		}
	}

	affix := "export"
	if sheetParam != "" {
		affix = sheetParam
	}
	filename := fmt.Sprintf("finance_%s_%s_%s-%s.xlsx", affix, financeAssetNo, strings.ReplaceAll(startS, "-", ""), strings.ReplaceAll(endS, "-", ""))
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Header("X-Asset-No", financeAssetNo)
	if err := f.Write(c.Writer); err != nil {
		common.SysError("finance export write failed: " + err.Error())
	}
}
