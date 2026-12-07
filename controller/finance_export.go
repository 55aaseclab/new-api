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
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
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
	Closing  float64 `json:"closing"`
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

type financeAdjustRow struct {
	UserId  int   `json:"user_id"`
	Delta   int64 `json:"delta"`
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

	// settled recharges (new-api side)
	var topupsAll []financeTopupRow
	if err := model.DB.Raw(`
		SELECT id, user_id, trade_no, amount, complete_time, payment_method
		FROM top_ups WHERE status = 'success'
		  AND complete_time >= ? AND complete_time < ?
		ORDER BY complete_time, id`, startSec, endSec).Scan(&topupsAll).Error; err != nil {
		common.SysError("finance detail topups: " + err.Error())
	}
	topups := make([]financeTopupRow, 0, len(topupsAll))
	for _, t := range topupsAll {
		if keepUser(t.UserId) {
			topups = append(topups, t)
		}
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

	// consumption, gifts, admin adjustments (all quota units, target-attributed)
	var consumesAll []financeConsumeRow
	_ = model.DB.Raw(`SELECT user_id, created_at, quota FROM logs WHERE type = 2 AND created_at >= ? AND created_at < ?`, startSec, endSec).Scan(&consumesAll).Error
	consumes := make([]financeConsumeRow, 0, len(consumesAll))
	for _, r := range consumesAll {
		if keepUser(r.UserId) {
			consumes = append(consumes, r)
		}
	}
	var checkinsAll []financeGiftRow
	_ = model.DB.Raw(`SELECT user_id, quota_awarded AS quota, created_at AS t FROM checkins WHERE created_at >= ? AND created_at < ?`, startSec, endSec).Scan(&checkinsAll).Error
	checkins := make([]financeGiftRow, 0, len(checkinsAll))
	for _, g := range checkinsAll {
		if keepUser(g.UserId) {
			checkins = append(checkins, g)
		}
	}
	var redeemsAll []financeGiftRow
	_ = model.DB.Raw(`SELECT used_user_id AS user_id, quota, redeemed_time AS t FROM redemptions WHERE used_user_id > 0 AND redeemed_time >= ? AND redeemed_time < ?`, startSec, endSec).Scan(&redeemsAll).Error
	redeems := make([]financeGiftRow, 0, len(redeemsAll))
	for _, g := range redeemsAll {
		if keepUser(g.UserId) {
			redeems = append(redeems, g)
		}
	}

	type auditRow struct {
		Id        int64  `json:"id"`
		UserId    int    `json:"user_id"`
		Action    string `json:"action"`
		Content   string `json:"content"`
		CreatedAt int64  `json:"created_at"`
		Other     string `json:"other"`
	}
	var auditsAll []auditRow
	_ = model.DB.Raw(`SELECT id, user_id, action, content, created_at, other FROM audit_logs WHERE action LIKE 'user.quota%' AND created_at >= ? AND created_at < ? ORDER BY created_at, id`, startSec, endSec).Scan(&auditsAll).Error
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
		if err := json.Unmarshal([]byte(a.Other), &o); err == nil && (o.Op.Params.To != 0 || o.Op.Params.From != 0) {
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
	audits := make([]auditRow, 0, len(auditsAll))
	for _, a := range auditsAll {
		if uid, _, ok := parseAdjust(a); ok && keepUser(uid) {
			audits = append(audits, a)
		}
	}
	var adjusts []financeAdjustRow
	for _, a := range audits {
		if uid, d, ok := parseAdjust(a); ok {
			adjusts = append(adjusts, financeAdjustRow{UserId: uid, Delta: d, TimeSec: a.CreatedAt})
		}
	}

	// balances: current + mutations after endSec (quota units)
	type balRow struct {
		Id        int    `json:"id"`
		Username  string `json:"username"`
		Quota     int64  `json:"quota"`
		AffQuota  int64  `json:"aff_quota"`
		AffHist   int64  `json:"aff_history"`
		CreatedAt int64  `json:"created_at"`
	}
	var users []balRow
	_ = model.DB.Raw(`SELECT id, username, quota, aff_quota, aff_history AS aff_hist, created_at FROM users`).Scan(&users)
	nameOf := map[int]string{}
	curOf := map[int]int64{}
	affPend := map[int]int64{}
	createdInPeriod := map[int]bool{}
	affHist := map[int]int64{}
	for _, u := range users {
		nameOf[u.Id] = u.Username
		curOf[u.Id] = u.Quota
		affPend[u.Id] = u.AffQuota
		affHist[u.Id] = u.AffHist
		if u.CreatedAt >= startSec && u.CreatedAt < endSec {
			// 账期内创建的账户（含管理员直接创建、被邀请注册）：期初=0
			createdInPeriod[u.Id] = true
		}
	}
	nameOfDeleted := func(id int) (string, bool) {
		for _, u := range users {
			if u.Id == id {
				return "", false
			}
		}
		return fmt.Sprintf("(已删除账号 #%d)", id), true
	}
	var consumeAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(quota) AS v FROM logs WHERE type = 2 AND created_at >= ? GROUP BY user_id`, endSec).Scan(&consumeAfter)
	var creditAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(amount) AS v FROM top_ups WHERE status='success' AND complete_time >= ? GROUP BY user_id`, endSec).Scan(&creditAfter)
	var giftAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(quota_awarded) AS v FROM checkins WHERE created_at >= ? GROUP BY user_id`, endSec).Scan(&giftAfter)
	var redeemAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT used_user_id AS u, SUM(quota) AS v FROM redemptions WHERE used_user_id > 0 AND redeemed_time >= ? GROUP BY used_user_id`, endSec).Scan(&redeemAfter)
	var auditAfter []auditRow
	_ = model.DB.Raw(`SELECT id, user_id, action, content, created_at, other FROM audit_logs WHERE action LIKE 'user.quota%' AND created_at >= ? ORDER BY created_at, id`, endSec).Scan(&auditAfter)

	// per-user aggregation (quota units)
	inCredit := map[int]int64{}
	inConsume := map[int]int64{}
	inRedeem := map[int]int64{}
	inCheckin := map[int]int64{}
	inAdjust := map[int]int64{}
	afterCredit := map[int]int64{}
	afterConsume := map[int]int64{}
	afterRedeem := map[int]int64{}
	afterCheckin := map[int]int64{}
	afterAdjust := map[int]int64{}
	touch := map[int]bool{}
	// invitation income (quota units): inviter earns QuotaForInvitee per invited
	// registration in period. Rate history: $2 (1000000) before 2026-12-05,
	// current option value since.
	inviteRate := int64(1000000)
	var rateOpt string
	_ = model.DB.Raw(`SELECT value FROM options WHERE key = 'QuotaForInvitee'`).Scan(&rateOpt).Error
	if v, err := strconv.ParseInt(strings.TrimSpace(rateOpt), 10, 64); err == nil && v > 0 {
		inviteRate = v
	}
	rateBoundary := int64(1796467200) // 2026-12-05 00:00 +08:00 — rate changed 2 -> 20
	inviteRateAt := func(createdAt int64) int64 {
		if createdAt >= rateBoundary {
			return inviteRate
		}
		return 1000000
	}
	type inviteeRow struct {
		Id        int   `json:"id"`
		InviterId int   `json:"inviter_id"`
		CreatedAt int64 `json:"created_at"`
	}
	var invitees []inviteeRow
	_ = model.DB.Raw(`SELECT id, inviter_id, created_at FROM users WHERE inviter_id > 0 AND deleted_at IS NULL`).Scan(&invitees)
	inviteIncome := map[int]int64{}
	inviteeGrant := map[int]int64{}
	afterInvite := map[int]int64{}
	for _, iv := range invitees {
		rate := inviteRateAt(iv.CreatedAt)
		if selfOnly {
			// self 模式：只处理自己作为邀请人（邀请所得）或被邀请人（被邀奖励）的记录
			if iv.InviterId == scopeUID && iv.CreatedAt >= startSec && iv.CreatedAt < endSec {
				inviteIncome[scopeUID] += rate
			}
			if iv.InviterId == scopeUID && iv.CreatedAt >= endSec {
				afterInvite[scopeUID] += rate
			}
			if iv.Id == scopeUID && iv.CreatedAt >= startSec && iv.CreatedAt < endSec {
				inviteeGrant[scopeUID] = rate
				createdInPeriod[scopeUID] = true
			}
			touch[scopeUID] = true
			continue
		}
		if iv.CreatedAt >= startSec && iv.CreatedAt < endSec {
			inviteIncome[iv.InviterId] += rate
			touch[iv.InviterId] = true
			inviteeGrant[iv.Id] = rate
			createdInPeriod[iv.Id] = true
		} else if iv.CreatedAt >= endSec {
			afterInvite[iv.InviterId] += rate
		}
	}
	for _, t := range topups {
		inCredit[t.UserId] += int64(float64(t.Amount) * financeQuotaPerUsd)
		touch[t.UserId] = true
	}
	for _, a := range adjusts {
		inAdjust[a.UserId] += a.Delta
		touch[a.UserId] = true
	}
	for _, r := range consumes {
		inConsume[r.UserId] += r.Quota
		touch[r.UserId] = true
	}
	for _, g := range checkins {
		inCheckin[g.UserId] += g.Quota
		touch[g.UserId] = true
	}
	for _, g := range redeems {
		inRedeem[g.UserId] += g.Quota
		touch[g.UserId] = true
	}
	for _, r := range creditAfter {
		if keepUser(r.UserId) {
			afterCredit[r.UserId] += int64(float64(r.Total) * financeQuotaPerUsd)
		}
	}
	for _, a := range auditAfter {
		if uid, d, ok := parseAdjust(a); ok && keepUser(uid) {
			afterAdjust[uid] += d
		}
	}
	for _, r := range giftAfter {
		if keepUser(r.UserId) {
			afterCheckin[r.UserId] += r.Total
		}
	}
	for _, r := range redeemAfter {
		if keepUser(r.UserId) {
			afterRedeem[r.UserId] += r.Total
		}
	}
	for _, r := range consumeAfter {
		if keepUser(r.UserId) {
			afterConsume[r.UserId] = r.Total
		}
	}
	invWithdrawn := map[int]int64{}
	// per-user opening: forward-compute from ALL movements before startSec
	var beforeConsume []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(quota) AS v FROM logs WHERE type = 2 AND created_at < ? GROUP BY user_id`, startSec).Scan(&beforeConsume)
	var beforeTopup []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(amount*500000) AS v FROM top_ups WHERE status='success' AND complete_time < ? GROUP BY user_id`, startSec).Scan(&beforeTopup)
	var beforeCheckin []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(quota_awarded) AS v FROM checkins WHERE created_at < ? GROUP BY user_id`, startSec).Scan(&beforeCheckin)
	var beforeRedeem []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT used_user_id AS u, SUM(quota) AS v FROM redemptions WHERE used_user_id > 0 AND redeemed_time < ? GROUP BY used_user_id`, startSec).Scan(&beforeRedeem)
	var beforeAudit []auditRow
	_ = model.DB.Raw(`SELECT id, user_id, action, content, created_at, other FROM audit_logs WHERE action LIKE 'user.quota%' AND created_at < ? ORDER BY created_at, id`, startSec).Scan(&beforeAudit)
	var beforeInvitees []inviteeRow
	_ = model.DB.Raw(`SELECT id, inviter_id, created_at FROM users WHERE inviter_id > 0 AND deleted_at IS NULL AND created_at < ?`).Scan(&beforeInvitees)
	beforeNet := map[int]int64{}
	for _, u := range users {
		if u.CreatedAt < startSec {
			beforeNet[u.Id] += 1000000 // 注册赠送（旧费率 $2 = 1M quota）
		}
	}
	for _, r := range beforeTopup {
		beforeNet[r.UserId] += r.Total * 500000
	}
	for _, r := range beforeConsume {
		beforeNet[r.UserId] -= r.Total
	}
	for _, r := range beforeCheckin {
		beforeNet[r.UserId] += r.Total
	}
	for _, r := range beforeRedeem {
		beforeNet[r.UserId] += r.Total
	}
	for _, a := range beforeAudit {
		if uid, d, ok := parseAdjust(a); ok {
			beforeNet[uid] += d
		}
	}
	for _, iv := range beforeInvitees {
		beforeNet[iv.InviterId] += 1000000 // 邀请所得（旧费率 $2）
	}
	for _, u := range users {
		if keepUser(u.Id) {
			invWithdrawn[u.Id] = u.AffHist - u.AffQuota
		}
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
		sort.Slice(orphans, func(i, j int) bool { return *orphans[i].PaidAt < *orphans[j].PaidAt })
		for _, o := range orphans {
			detail.Recharges = append(detail.Recharges, financeRecharge{
				TradeNo: o.OutTradeNo, WxTradeNo: *o.TradeNo,
				PaidAt: financeFmt(*o.PaidAt), Money: float64(*o.MoneyCents) / 100,
				Currency: "CNY", PaymentMethod: "wxpay",
				Note: "待核对：网关侧无对应充值记录（可能回调未达）",
			})
		}
	}

	// per-account summary
	if selfOnly {
		touch[scopeUID] = true
	}
	ids := make([]int, 0, len(touch))
	for id := range touch {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		curUsd := financeUsd(float64(curOf[id]))
		afterUsd := financeUsd(float64(afterCredit[id] + afterInvite[id] + afterRedeem[id] + afterCheckin[id] + afterAdjust[id] - afterConsume[id]))
		ending := curUsd - afterUsd
		rechargeUsd := financeUsd(float64(inCredit[id]))
		inviteUsd := financeUsd(float64(inviteIncome[id]))
		redeemUsd := financeUsd(float64(inRedeem[id]))
		checkinUsd := financeUsd(float64(inCheckin[id]))
		inviteeUsd := financeUsd(float64(inviteeGrant[id]))
		consumeUsd := financeUsd(float64(inConsume[id]))
		adjustUsd := financeUsd(float64(inAdjust[id]))
		invWithdUsd := financeUsd(float64(invWithdrawn[id]))
		// 期初 = 正向计算：建号(0) + 账期前全部变动（充值+消费+邀请+调整+提现）
		opening := financeUsd(float64(beforeNet[id]))
		if createdInPeriod[id] {
			opening = 0
		}
		if opening < 0 {
			opening = 0
		}
		uname, deleted := nameOfDeleted(id)
		if !deleted {
			uname = nameOf[id]
		}
		detail.Accounts = append(detail.Accounts, financeAccount{
			UserId: id, Username: uname, Opening: opening,
			Recharge: rechargeUsd, Refund: 0,
			Consume: consumeUsd, Invite: inviteUsd, AffPend: financeUsd(float64(affPend[id])),
			Invitee: inviteeUsd, InvWithd: invWithdUsd, Redeem: redeemUsd,
			Checkin: checkinUsd, Adjust: adjustUsd, Closing: ending,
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
		if err := json.Unmarshal([]byte(cfg), &m); err == nil {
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
		textRow(sheetAccount, 1, []interface{}{"内部账户ID", "期初额度($)", "充值入账($)", "邀请所得($)", "邀请佣金提现到账($)", "邀请佣金未提现($)", "被邀请奖励($)", "兑换码($)", "签到($)", "调整($)", "消费($)", "退款扣回($)", "期末额度($)"})
	}
	r = 2
	for _, a := range detail.Accounts {
			textRow(sheetAccount, r, []interface{}{a.UserId, a.Opening, a.Recharge, a.Invite, a.InvWithd, a.AffPend, a.Invitee, a.Redeem, a.Checkin, a.Adjust, a.Consume, a.Refund, a.Closing})
		r++
	}
	if want(sheetAccount) {
		sumOpening, sumRecharge, sumConsume, sumInvite, sumInvWithd, sumAffPend, sumInvitee, sumRedeem, sumCheckin, sumAdjust, sumClosing := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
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
			sumClosing += a.Closing
		}
		textRow(sheetAccount, r, []interface{}{"合计", sumOpening, sumRecharge, sumInvite, sumInvWithd, sumAffPend, sumInvitee, sumRedeem, sumCheckin, sumAdjust, sumConsume, 0.0, sumClosing})
		for col, code := range map[string]string{"B": "0.0000", "C": "0.00", "E": "0.0000", "F": "0.00", "G": "0.00", "H": "0.00", "I": "0.00", "J": "0.00", "K": "0.00", "L": "0.00", "M": "0.00", "N": "0.00", "O": "0.0000"} {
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
