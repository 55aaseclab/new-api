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

// Finance export (AS-00000062): cashier-grade export reconciled against the
// WeChat merchant bill. All dates are Asia/Shanghai (UTC+8, no DST); both
// boundary days are inclusive. Period attribution uses the WeChat paid_at
// time (= top_ups.complete_time for settled rows).
const (
	financeAssetNo    = "AS-00000062"
	financePayDBPath  = "/data/pay-orders.db"
	financeQuotaPerUsd = 500000.0
)

var financeCST = time.FixedZone("Asia/Shanghai", 8*3600)

type financeTopupRow struct {
	Id            int64   `json:"id"`
	UserId        int     `json:"user_id"`
	TradeNo       string  `json:"trade_no"`
	Money         float64 `json:"money"`
	Amount        int64   `json:"amount"`
	CompleteTime  int64   `json:"complete_time"`
	PaymentMethod string  `json:"payment_method"`
	WxTradeNo     *string `json:"wx_trade_no"`
	PaidAt        *int64  `json:"paid_at"`
	MoneyCents    *int64  `json:"money_cents"`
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
	Id        int64  `json:"id"`
	UserId    int    `json:"user_id"`
	CreatedAt int64  `json:"created_at"`
	Quota     int64  `json:"quota"`
	ModelName string `json:"model_name"`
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
	Content string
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
	startSec := st.Unix()
	endSec := ed.AddDate(0, 0, 1).Unix() // inclusive end day
	return startSec, endSec, startS, endS, true
}

func financeFmt(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).In(financeCST).Format("2006-01-02 15:04:05")
}

func financeUsd(quota int64) float64 {
	return float64(quota) / financeQuotaPerUsd
}

func financeOpenPayDB() (*gorm.DB, bool) {
	payDB, err := gorm.Open(sqlite.Open("file:"+financePayDBPath+"?mode=ro"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, false
	}
	return payDB, true
}

func financeNumberStyle(f *excelize.File, sheet, col, fmtCode string) {
	style, err := f.NewStyle(&excelize.Style{CustomNumFmt: &fmtCode})
	if err == nil {
		_ = f.SetColStyle(sheet, col, style)
	}
}

func financeTextRow(f *excelize.File, sheet string, row int, cells []interface{}) {
	line, _ := excelize.CoordinatesToCellName(1, row)
	_ = f.SetSheetRow(sheet, line, &cells)
}

// ExportFinance serves GET /api/user/finance/export?start=YYYY-MM-DD&end=YYYY-MM-DD
func ExportFinance(c *gin.Context) {
	startSec, endSec, startS, endS, ok := financeParseRange(c)
	if !ok {
		return
	}
	payDB, payOK := financeOpenPayDB()

	// ---- 1. recharges: top_ups(success) ⊕ orders (by trade_no) ----
	var topups []financeTopupRow
	if err := model.DB.Raw(`
		SELECT id, user_id, trade_no, money, amount, complete_time, payment_method
		FROM top_ups WHERE status = 'success'
		  AND complete_time >= ? AND complete_time < ?
		ORDER BY complete_time, id`, startSec, endSec).Scan(&topups).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "充值记录查询失败: " + err.Error()})
		return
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
		}
	}

	// ---- 2. consumption ----
	var consumes []financeConsumeRow
	if err := model.DB.Raw(`
		SELECT id, user_id, created_at, quota, model_name
		FROM logs WHERE type = 2 AND created_at >= ? AND created_at < ?
		ORDER BY created_at, id`, startSec, endSec).Scan(&consumes).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "消费记录查询失败: " + err.Error()})
		return
	}

	// ---- 3. gifts: checkins + redeemed codes ----
	var checkins []financeGiftRow
	_ = model.DB.Raw(`SELECT user_id, quota_awarded AS quota, created_at AS t FROM checkins WHERE created_at >= ? AND created_at < ?`, startSec, endSec).Scan(&checkins).Error
	var redeems []financeGiftRow
	_ = model.DB.Raw(`SELECT used_user_id AS user_id, quota, redeemed_time AS t FROM redemptions WHERE used_user_id > 0 AND redeemed_time >= ? AND redeemed_time < ?`, startSec, endSec).Scan(&redeems).Error

	// ---- 4. adjustments: audit user.quota_* (delta from op.params from/to) ----
	type auditRow struct {
		Id        int64           `json:"id"`
		UserId    int             `json:"user_id"`
		Action    string          `json:"action"`
		Content   string          `json:"content"`
		CreatedAt int64           `json:"created_at"`
		Other     json.RawMessage `json:"other"`
	}
	var audits []auditRow
	_ = model.DB.Raw(`SELECT id, user_id, action, content, created_at, other FROM audit_logs WHERE action LIKE 'user.quota%' AND created_at >= ? AND created_at < ? ORDER BY created_at, id`, startSec, endSec).Scan(&audits).Error
	type params struct {
		From int64 `json:"from"`
		To   int64 `json:"to"`
		Mode string `json:"mode"`
	}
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
		if err := json.Unmarshal(a.Other, &o); err == nil && (o.Op.Params.To != 0 || o.Op.Params.From != 0) {
			uid := o.Op.Params.TargetUserID
			if uid == 0 {
				uid = a.UserId
			}
			return uid, o.Op.Params.To - o.Op.Params.From, true
		}
		re := regexp.MustCompile(`-?\d+`)
		if nums := re.FindAllString(a.Content, -1); len(nums) > 0 {
			if v, err := strconv.ParseInt(nums[len(nums)-1], 10, 64); err == nil {
				if strings.Contains(a.Content, "Increased") {
					return a.UserId, v, true
				}
			}
		}
		return a.UserId, 0, false
	}
	var adjusts []financeAdjustRow
	for _, a := range audits {
		if uid, d, okd := parseAdjust(a); okd {
			adjusts = append(adjusts, financeAdjustRow{UserId: uid, Delta: d, TimeSec: a.CreatedAt, Content: a.Content})
		}
	}

	// ---- 5. mutations after endSec (for opening/closing balance reconstruction) ----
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
	var checkinAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, SUM(quota_awarded) AS v FROM checkins WHERE created_at >= ? GROUP BY user_id`, endSec).Scan(&checkinAfter)
	var redeemAfter []struct {
		UserId int   `json:"u"`
		Total  int64 `json:"v"`
	}
	_ = model.DB.Raw(`SELECT used_user_id AS u, SUM(quota) AS v FROM redemptions WHERE used_user_id > 0 AND redeemed_time >= ? GROUP BY used_user_id`, endSec).Scan(&redeemAfter)
	var adjustAfter []struct {
		UserId int             `json:"u"`
		Total  int64           `json:"v"`
		Other  json.RawMessage `json:"other"`
		Content string         `json:"content"`
	}
	_ = model.DB.Raw(`SELECT user_id AS u, 0 AS v, other, content FROM audit_logs WHERE action LIKE 'user.quota%' AND created_at >= ? ORDER BY created_at, id`, endSec).Scan(&adjustAfter)
	afterAdjust := map[int]int64{}
	for _, a := range adjustAfter {
		var o struct {
			Op struct {
				Params struct {
					From         int64 `json:"from"`
					To           int64 `json:"to"`
					TargetUserID int   `json:"target_user_id"`
				} `json:"params"`
			} `json:"op"`
		}
		if json.Unmarshal(a.Other, &o) == nil {
			uid := o.Op.Params.TargetUserID
			if uid == 0 {
				uid = a.UserId
			}
			afterAdjust[uid] += o.Op.Params.To - o.Op.Params.From
		} else if strings.Contains(a.Content, "Increased") {
			re := regexp.MustCompile(`-?\d+`)
			if nums := re.FindAllString(a.Content, -1); len(nums) > 0 {
				if v, e := strconv.ParseInt(nums[len(nums)-1], 10, 64); e == nil {
					afterAdjust[a.UserId] += v
				}
			}
		}
	}
	afterCredit := map[int]int64{}
	for _, r := range creditAfter {
		afterCredit[r.UserId] = r.Total
	}
	afterGift := map[int]int64{}
	for _, r := range checkinAfter {
		afterGift[r.UserId] += r.Total
	}
	for _, r := range redeemAfter {
		afterGift[r.UserId] += r.Total
	}
	afterConsume := map[int]int64{}
	for _, r := range consumeAfter {
		afterConsume[r.UserId] = r.Total
	}

	// usernames
	type unameRow struct {
		Id       int    `json:"id"`
		Username string `json:"username"`
		Quota    int64  `json:"quota"`
	}
	var unames []unameRow
	_ = model.DB.Raw(`SELECT id, username, quota FROM users`).Scan(&unames)
	nameOf := map[int]string{}
	curOf := map[int]int64{}
	for _, u := range unames {
		nameOf[u.Id] = u.Username
		curOf[u.Id] = u.Quota
	}

	// aggregate per user
	inCredit := map[int]int64{}
	inConsume := map[int]int64{}
	inCheckin := map[int]int64{}
	inRedeem := map[int]int64{}
	inAdjust := map[int]int64{}
	touch := map[int]bool{}
	for _, t := range topups {
		inCredit[t.UserId] += t.Amount
		touch[t.UserId] = true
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
	for _, a := range adjusts {
		inAdjust[a.UserId] += a.Delta
		touch[a.UserId] = true
	}
	ids := make([]int, 0, len(touch))
	for id := range touch {
		ids = append(ids, id)
	}
	sort.Ints(ids)

	// ---- build workbook ----
	f := excelize.NewFile()
	sheetRecharge := "充值明细"
	sheetRefund := "退款明细"
	sheetConsume := "消费明细"
	sheetAccount := "按账户汇总"
	sheetCurrency := "按币种汇总"
	sheetReview := "待核对"
	for _, sh := range []string{sheetRecharge, sheetRefund, sheetConsume, sheetAccount, sheetCurrency, sheetReview} {
		_, _ = f.NewSheet(sh)
	}
	_ = f.DeleteSheet("Sheet1")

	// Sheet 1: recharges
	financeTextRow(f, sheetRecharge, 1, []interface{}{"充值记录ID", "商户订单号", "微信支付交易号", "内部账户ID", "支付成功时间", "额度入账时间", "实付金额(CNY)", "币种", "到账额度($)", "支付方式", "备注"})
	r := 2
	var totalCents, totalAmount int64
	for _, t := range topups {
		paidAt := t.CompleteTime
		cents := int64(t.Money * 100)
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
		financeTextRow(f, sheetRecharge, r, []interface{}{t.Id, t.TradeNo, wxNo, t.UserId, financeFmt(paidAt), financeFmt(t.CompleteTime), float64(cents) / 100, "CNY", float64(t.Amount), t.PaymentMethod, note})
		r++
		totalCents += cents
		totalAmount += t.Amount
	}
	financeTextRow(f, sheetRecharge, r+1, []interface{}{"合计", "", "", "", "", "", float64(totalCents) / 100, "CNY", float64(totalAmount), "", "每笔仅归集一次（trade_no 唯一，重复回调天然合并）"})
	financeNumberStyle(f, sheetRecharge, "G", "0.00")
	financeNumberStyle(f, sheetRecharge, "I", "0.00")

	// Sheet 2: refunds (capability absent at pinned version)
	financeTextRow(f, sheetRefund, 1, []interface{}{"退款单号", "微信退款单号", "原商户订单号", "退款成功时间", "退款金额(CNY)", "币种", "实际扣回额度($)"})
	financeTextRow(f, sheetRefund, 2, []interface{}{"", "", "", "", "", "", ""})
	financeTextRow(f, sheetRefund, 4, []interface{}{fmt.Sprintf("覆盖范围说明：%s 固定版本 pay-gateway@806fdf0 未实现退款能力（源码无 refund 路径），当前账期无退款数据；跨月退款与同一订单多次部分退款的列已预留，退款归入其成功发生账期。", financeAssetNo)})

	// Sheet 3: consumption
	financeTextRow(f, sheetConsume, 1, []interface{}{"扣费记录ID", "内部账户ID", "扣费时间", "扣减额度($)", "模型"})
	r = 2
	for _, l := range consumes {
		financeTextRow(f, sheetConsume, r, []interface{}{l.Id, l.UserId, financeFmt(l.CreatedAt), financeUsd(l.Quota), l.ModelName})
		r++
	}
	financeNumberStyle(f, sheetConsume, "D", "0.0000")

	// Sheet 4: per-account summary
	financeTextRow(f, sheetAccount, 1, []interface{}{"内部账户ID", "用户名", "期初额度($)", "充值入账($)", "退款扣回($)", "消费($)", "赠送-签到($)", "赠送-兑换码($)", "调整($)", "期末额度($)", "备注"})
	r = 2
	for _, id := range ids {
		cur := financeUsd(curOf[id])
		after := financeUsd(afterCredit[id] + afterGift[id] + afterAdjust[id] - afterConsume[id])
		ending := cur - after
		in := financeUsd(inCredit[id] + inCheckin[id] + inRedeem[id] + inAdjust[id] - inConsume[id])
		opening := ending - in
		note := ""
		financeTextRow(f, sheetAccount, r, []interface{}{id, nameOf[id], opening, financeUsd(inCredit[id]), 0.0, financeUsd(inConsume[id]), financeUsd(inCheckin[id]), financeUsd(inRedeem[id]), financeUsd(inAdjust[id]), ending, note})
		r++
	}
	for col, code := range map[string]string{"C": "0.0000", "D": "0.00", "F": "0.0000", "G": "0.0000", "H": "0.00", "I": "0.00", "J": "0.0000", "K": "0.0000"} {
		financeNumberStyle(f, sheetAccount, col, code)
	}
	financeTextRow(f, sheetAccount, r+1, []interface{}{"", "", "", "", "", "", "", "", "", "", "口径：期初/期末由当前余额与期间后变动重建；充值入账=支付成功且入账在本账期；管理员加额度与兑换码/签到计入赠送与调整；未捕获的直改额度会造成残差"})

	// Sheet 5: currency summary (amounts and quota in separate fields)
	var refundCents int64 // refunds not supported at pinned version
	financeTextRow(f, sheetCurrency, 1, []interface{}{"币种", "充值实收(CNY)", "退款(CNY)", "净收款(CNY)", "到账额度($)"})
	financeTextRow(f, sheetCurrency, 2, []interface{}{"CNY", float64(totalCents) / 100, float64(refundCents) / 100, float64(totalCents-refundCents) / 100, float64(totalAmount)})
	financeTextRow(f, sheetCurrency, 4, []interface{}{"口径：实收金额（微信账单口径）与网关额度为独立字段；金额来自 pay-gateway money_cents（分）原币种精确导出"})
	financeNumberStyle(f, sheetCurrency, "B", "0.00")
	financeNumberStyle(f, sheetCurrency, "C", "0.00")
	financeNumberStyle(f, sheetCurrency, "D", "0.00")
	financeNumberStyle(f, sheetCurrency, "E", "0.00")

	// Sheet 6: pending review
	financeTextRow(f, sheetReview, 1, []interface{}{"来源", "订单号", "状态", "金额(CNY)", "创建/支付时间", "说明"})
	r = 2
	reviewCount := 0
	if payOK {
		// paid orders without a settled top_up row
		for _, o := range ordersByTrade {
			if o.Status == 1 && !tradeSet[o.OutTradeNo] {
				inRange := (o.PaidAt != nil && *o.PaidAt >= startSec && *o.PaidAt < endSec) || (o.PaidAt == nil && o.CreatedAt >= startSec && o.CreatedAt < endSec)
				if !inRange {
					continue
				}
				financeTextRow(f, sheetReview, r, []interface{}{"pay-gateway", o.OutTradeNo, "已支付", float64(*o.MoneyCents) / 100, financeFmt(o.CreatedAt), "待核对：网关侧无对应充值记录（可能回调未达）"})
				r++
				reviewCount++
			}
		}
		// unpaid/failed orders inside the range (not on WeChat bill, listed for completeness)
		for _, o := range ordersByTrade {
			if o.Status != 1 && o.CreatedAt >= startSec && o.CreatedAt < endSec {
				financeTextRow(f, sheetReview, r, []interface{}{"pay-gateway", o.OutTradeNo, map[int]string{0: "未支付", 2: "已关闭"}[o.Status], float64(*o.MoneyCents) / 100, financeFmt(o.CreatedAt), "未支付订单，不会出现在微信账单"})
				r++
				reviewCount++
			}
		}
	}
	for _, t := range topups {
		if payOK && ordersByTrade[t.TradeNo] == nil {
			financeTextRow(f, sheetReview, r, []interface{}{"new-api", t.TradeNo, "success", t.Money, financeFmt(t.CompleteTime), "待核对：支付网关侧无对应订单"})
			r++
			reviewCount++
		}
	}
	if !payOK {
		financeTextRow(f, sheetReview, r, []interface{}{"系统", "", "", nil, "", fmt.Sprintf("支付网关库不可达（%s 未挂载），微信交易号/实付分与待核对清单缺失，仅按 new-api 侧导出", financePayDBPath)})
	}
	if reviewCount == 0 && payOK {
		financeTextRow(f, sheetReview, 2, []interface{}{"", "", "", nil, "", "本账期无待核对项"})
	}

	filename := fmt.Sprintf("finance_export_%s_%s-%s.xlsx", financeAssetNo, strings.ReplaceAll(startS, "-", ""), strings.ReplaceAll(endS, "-", ""))
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Header("X-Asset-No", financeAssetNo)
	if err := f.Write(c.Writer); err != nil {
		common.SysError("finance export write failed: " + err.Error())
	}
}
