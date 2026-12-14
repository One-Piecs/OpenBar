package trading

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	lbhttp "github.com/longbridge/openapi-go/http"
	lbjson "github.com/longbridge/openapi-go/trade/jsontypes"
)

var longbridgeSymbolPattern = regexp.MustCompile(`^[A-Z0-9]+(\.[A-Z0-9]+)?\.(US|HK|SH|SZ)$`)

func (c Config) LongbridgeAuthMode() string {
	if c.AuthMode == "oauth" {
		return "oauth"
	}
	return "apikey"
}

func isLongbridgeUSCredential(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) >= 7 && strings.EqualFold(s[:7], "bearer ") {
		s = strings.TrimSpace(s[7:])
	}
	return len(s) >= 3 && strings.EqualFold(s[:3], "us_")
}

func parseWholeShares(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.Contains(s, ".") {
		return 0, errors.New("Longbridge stock quantity must be a positive whole number of shares")
	}
	q, err := strconv.ParseUint(s, 10, 64)
	if err != nil || q == 0 {
		return 0, errors.New("Longbridge stock quantity must be a positive whole number of shares")
	}
	return q, nil
}

func validateLongbridgeConfig(c Config) error {
	if c.AccountMode != "" {
		return errors.New("Account mode is only applicable to Bitget")
	}
	if c.Market != Stock {
		return errors.New("Longbridge paper trading only supports stock accounts")
	}
	if !c.Demo {
		return errors.New("Longbridge integration only supports paper trading")
	}
	if c.Region != "" && c.Region != "global" && c.Region != "cn" {
		return errors.New("Longbridge region must be global or cn")
	}
	if c.AuthMode != "" && c.AuthMode != "apikey" && c.AuthMode != "oauth" {
		return errors.New("Longbridge auth mode must be apikey or oauth")
	}
	if c.LongbridgeAuthMode() == "oauth" {
		if strings.TrimSpace(c.OAuthClientID) == "" {
			return errors.New("Longbridge OAuth login is required")
		}
		if strings.ContainsAny(c.OAuthClientID, "\r\n") {
			return errors.New("Invalid credential characters")
		}
		return nil
	}
	if strings.TrimSpace(c.APIKey) == "" || strings.TrimSpace(c.Secret) == "" || strings.TrimSpace(c.Passphrase) == "" {
		return errors.New("App key, app secret and access token are required")
	}
	for _, s := range []string{c.APIKey, c.Secret, c.Passphrase} {
		if strings.ContainsAny(s, "\r\n") {
			return errors.New("Invalid credential characters")
		}
		if isLongbridgeUSCredential(s) {
			return errors.New("Longbridge US accounts do not support paper trading; use an HK/SG paper account")
		}
	}
	return nil
}

func validateLongbridgeSymbol(symbol string) error {
	if len(symbol) > 50 || !longbridgeSymbolPattern.MatchString(symbol) {
		return errors.New("Use a Longbridge stock symbol such as AAPL.US, 700.HK or 600519.SH")
	}
	return nil
}

func validateLongbridgeOrder(r OrderRequest) error {
	if r.MarginMode != "" {
		return errors.New("Stock orders cannot set margin mode")
	}
	if r.PositionSide != "" && r.PositionSide != "net" {
		return errors.New("Stock orders only support net position side")
	}
	return nil
}

func validateLongbridgeProtect(cfg Config, p Position, stopLoss, takeProfit string) error {
	if cfg.Market == Stock && p.Side != "long" {
		return errors.New("Stock protection is only supported for long positions")
	}
	if stopLoss != "" && takeProfit != "" {
		if p.Side == "long" && compare(stopLoss, takeProfit) >= 0 || p.Side == "short" && compare(stopLoss, takeProfit) <= 0 {
			return errors.New("Stop loss and take profit must follow the entry direction")
		}
	}
	return nil
}

func (c *Client) longbridgeHTTP(ctx context.Context) (*lbhttp.Client, context.Context, error) {
	opts := []lbhttp.Option{
		lbhttp.WithClient(c.http),
		lbhttp.WithURL(c.host),
		lbhttp.WithExtraHeaders(map[string]string{"x-papertrading": "true"}),
	}
	if c.cfg.LongbridgeAuthMode() == "oauth" {
		o, err := loadLongbridgeOAuth(ctx, c.host, c.cfg.OAuthClientID, c.http)
		if err != nil {
			return nil, ctx, err
		}
		ctx = withOAuthHTTP(ctx, c.http)
		opts = append(opts, lbhttp.WithOAuthClient(o))
	} else {
		opts = append(opts,
			lbhttp.WithAppKey(strings.TrimSpace(c.cfg.APIKey)),
			lbhttp.WithAppSecret(strings.TrimSpace(c.cfg.Secret)),
			lbhttp.WithAccessToken(strings.TrimSpace(c.cfg.Passphrase)),
		)
	}
	cli, err := lbhttp.New(opts...)
	if err != nil {
		return nil, ctx, c.longbridgeErr(err, false, "")
	}
	isUS, err := cli.IsUSCtx(ctx)
	if err != nil {
		return nil, ctx, c.longbridgeErr(err, false, "")
	}
	if isUS {
		return nil, ctx, errors.New("Longbridge US accounts do not support paper trading; use an HK/SG paper account")
	}
	return cli, ctx, nil
}

func (c *Client) longbridgeErr(err error, write bool, clientID string) error {
	if err == nil {
		return nil
	}
	var regionErr *lbhttp.RegionRestrictedError
	if errors.As(err, &regionErr) {
		return errors.New("Longbridge US accounts do not support paper trading; use an HK/SG paper account")
	}
	var ae *lbhttp.ApiError
	if errors.As(err, &ae) {
		if write && ae.HttpStatus >= 500 {
			return &UnknownOutcome{ClientID: clientID}
		}
		msg := cmp.Or(strings.TrimSpace(ae.Message), fmt.Sprintf("HTTP %d", ae.HttpStatus))
		code := strconv.Itoa(ae.Code)
		if ae.Code == 0 {
			code = strconv.Itoa(ae.HttpStatus)
		}
		return &APIError{Exchange: Longbridge, Code: c.redact(code), Message: c.redact(msg)}
	}
	if write {
		return &UnknownOutcome{ClientID: clientID}
	}
	return errors.New(c.redact(err.Error()))
}

func decimalOrZero(s string) string {
	s = strings.TrimSpace(s)
	if !decimalPattern.MatchString(strings.TrimPrefix(s, "-")) {
		return "0"
	}
	return s
}

func (c *Client) longbridgeBalances(ctx context.Context) ([]Balance, error) {
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return nil, err
	}
	var resp lbjson.AccountBalances
	if err := cli.Get(ctx, "/v1/asset/account", nil, &resp); err != nil {
		return nil, c.longbridgeErr(err, false, "")
	}
	type agg struct{ free, locked, total string }
	byAsset := map[string]agg{}
	addCash := func(asset, free, locked, total string) {
		asset = strings.ToUpper(strings.TrimSpace(asset))
		if asset == "" {
			return
		}
		free = decimalOrZero(free)
		locked = decimalOrZero(locked)
		if total == "" {
			total = add(free, locked)
		} else {
			total = decimalOrZero(total)
		}
		cur := byAsset[asset]
		if cur.free == "" {
			byAsset[asset] = agg{free: free, locked: locked, total: total}
			return
		}
		byAsset[asset] = agg{
			free:   add(cur.free, free),
			locked: add(cur.locked, locked),
			total:  add(cur.total, total),
		}
	}
	for _, acct := range resp.List {
		if acct == nil {
			continue
		}
		if len(acct.CashInfos) > 0 {
			for _, ci := range acct.CashInfos {
				if ci == nil {
					continue
				}
				addCash(ci.Currency, ci.AvailableCash, ci.FrozenCash, "")
			}
		} else if acct.Currency != "" {
			addCash(acct.Currency, acct.TotalCash, "0", cmp.Or(acct.NetAssets, acct.TotalCash))
		}
	}
	keys := make([]string, 0, len(byAsset))
	for k, a := range byAsset {
		if nonzero(a.free) || nonzero(a.locked) || nonzero(a.total) {
			keys = append(keys, k)
		}
	}
	priority := func(asset string) int {
		switch asset {
		case "USD":
			return 0
		case "HKD":
			return 1
		case "CNH":
			return 2
		default:
			return 3
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		pi, pj := priority(keys[i]), priority(keys[j])
		if pi != pj {
			return pi < pj
		}
		return keys[i] < keys[j]
	})
	out := make([]Balance, 0, len(keys))
	for _, k := range keys {
		a := byAsset[k]
		out = append(out, Balance{Asset: k, Free: a.free, Locked: a.locked, Total: a.total})
	}
	return out, nil
}

func (c *Client) longbridgePositions(ctx context.Context, symbol string) ([]Position, error) {
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return nil, err
	}
	var q url.Values
	if symbol != "" {
		q = url.Values{"symbol": {symbol}}
	}
	var resp lbjson.StockPositions
	if err := cli.Get(ctx, "/v1/asset/stock", q, &resp); err != nil {
		return nil, c.longbridgeErr(err, false, "")
	}
	var out []Position
	for _, ch := range resp.List {
		if ch == nil {
			continue
		}
		for _, sp := range ch.Positions {
			if sp == nil || !nonzero(sp.Quantity) {
				continue
			}
			if symbol != "" && !strings.EqualFold(sp.Symbol, symbol) {
				continue
			}
			amt := strings.TrimSpace(sp.Quantity)
			side := "long"
			if strings.HasPrefix(amt, "-") {
				side = "short"
				amt = abs(amt)
			}
			out = append(out, Position{
				Symbol:       strings.ToUpper(sp.Symbol),
				Side:         side,
				Amount:       amt,
				EntryPrice:   strings.TrimSpace(sp.CostPrice),
				PositionSide: "net",
				Leverage:     "1",
			})
		}
	}
	return out, nil
}

func longbridgeTimeMs(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		if n < 100_000_000_000 {
			n *= 1000
		}
		return strconv.FormatInt(n, 10)
	}
	return raw
}

func longbridgeNormStatus(status string) string {
	switch status {
	case "FilledStatus":
		return "filled"
	case "PartialFilledStatus":
		return "partially_filled"
	case "NewStatus":
		return "new"
	case "NotReported", "ReplacedNotReported", "ProtectedNotReported", "VarietiesNotReported", "DelayedNotReported":
		return "not_reported"
	case "WaitToNew":
		return "pending"
	case "WaitToReplace", "PendingReplaceStatus":
		return "replacing"
	case "ReplacedStatus":
		return "replaced"
	case "WaitToCancel", "PendingCancelStatus":
		return "canceling"
	case "CanceledStatus":
		return "canceled"
	case "RejectedStatus":
		return "rejected"
	case "ExpiredStatus":
		return "expired"
	case "PartialWithdrawal":
		return "partially_canceled"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func isLongbridgeWorkingStatus(status string) bool {
	switch status {
	case "NotReported", "ReplacedNotReported", "ProtectedNotReported", "VarietiesNotReported",
		"DelayedNotReported", "WaitToNew", "NewStatus", "WaitToReplace", "PendingReplaceStatus",
		"ReplacedStatus", "PartialFilledStatus", "WaitToCancel", "PendingCancelStatus":
		return true
	}
	return false
}

func longbridgeRemarkClientID(remark string) (clientID, protectKind string) {
	r := strings.TrimSpace(remark)
	switch {
	case strings.HasPrefix(r, "sl:"):
		id := strings.TrimSpace(strings.TrimPrefix(r, "sl:"))
		if idPattern.MatchString(id) {
			return id, "stop_loss"
		}
	case strings.HasPrefix(r, "tp:"):
		id := strings.TrimSpace(strings.TrimPrefix(r, "tp:"))
		if idPattern.MatchString(id) {
			return id, "take_profit"
		}
	default:
		if idPattern.MatchString(r) {
			return r, ""
		}
	}
	return "", ""
}

func convertLongbridgeOrder(o *lbjson.Order) (Order, []Order) {
	side := "buy"
	if strings.EqualFold(o.Side, "Sell") {
		side = "sell"
	}
	clientID, protectKind := longbridgeRemarkClientID(o.Remark)
	ordType := "limit"
	algo := false
	reduceOnly := false
	switch strings.ToUpper(o.OrderType) {
	case "MO", "AO":
		ordType = "market"
	case "MIT", "LIT", "TSLPAMT", "TSLPPCT", "TSMAMT", "TSMPCT":
		ordType = cmp.Or(protectKind, "stop_loss")
		algo = true
		reduceOnly = true
	default:
		ordType = "limit"
	}
	ord := Order{
		ID:           o.OrderId,
		ClientID:     clientID,
		Symbol:       strings.ToUpper(o.Symbol),
		Side:         side,
		Type:         ordType,
		Amount:       o.Quantity,
		Price:        o.Price,
		Filled:       o.ExecutedQuantity,
		Status:       longbridgeNormStatus(o.Status),
		TriggerPrice: o.TriggerPrice,
		PositionSide: "net",
		Time:         longbridgeTimeMs(cmp.Or(o.UpdatedAt, o.SubmittedAt)),
		AvgPrice:     o.ExecutedPrice,
		ReduceOnly:   reduceOnly,
		Algo:         algo,
	}
	if algo {
		setExitTrigger(&ord)
	}
	oppSide := "sell"
	if side == "sell" {
		oppSide = "buy"
	}
	var attached []Order
	for _, ao := range o.AttachedOrders {
		if ao.Withdrawn || !isLongbridgeWorkingStatus(ao.Status) {
			continue
		}
		kind := "stop_loss"
		disp := strings.ToLower(ao.AttachedTypeDisplay)
		if strings.Contains(disp, "profit") || strings.Contains(disp, "take") {
			kind = "take_profit"
		}
		sub := Order{
			ID:           ao.OrderId,
			Symbol:       strings.ToUpper(o.Symbol),
			Side:         oppSide,
			Type:         kind,
			Amount:       cmp.Or(ao.Quantity, o.Quantity),
			Price:        ao.SubmitPrice,
			Filled:       ao.ExecutedQty,
			Status:       longbridgeNormStatus(ao.Status),
			TriggerPrice: ao.TriggerPrice,
			PositionSide: "net",
			Time:         longbridgeTimeMs(cmp.Or(ao.UpdatedAt, ao.SubmittedAt)),
			AvgPrice:     ao.ExecutedPrice,
			ReduceOnly:   true,
			Algo:         true,
			Attached:     true,
		}
		setExitTrigger(&sub)
		attached = append(attached, sub)
	}
	return ord, attached
}

func (c *Client) longbridgeOrders(ctx context.Context, symbol string, history bool) ([]Order, error) {
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return nil, err
	}
	todayVals := url.Values{}
	if symbol != "" {
		todayVals.Set("symbol", symbol)
	}
	var todayResp lbjson.Orders
	if err := cli.Get(ctx, "/v1/trade/order/today", todayVals, &todayResp); err != nil {
		return nil, c.longbridgeErr(err, false, "")
	}
	if !history {
		var out []Order
		for _, o := range todayResp.Orders {
			if o == nil {
				continue
			}
			if symbol != "" && !strings.EqualFold(o.Symbol, symbol) {
				continue
			}
			ord, attached := convertLongbridgeOrder(o)
			if isLongbridgeWorkingStatus(o.Status) {
				out = append(out, ord)
			}
			out = append(out, attached...)
		}
		return out, nil
	}

	now := c.now().UTC()
	histVals := url.Values{}
	if symbol != "" {
		histVals.Set("symbol", symbol)
	}
	histVals.Set("start_at", strconv.FormatInt(now.AddDate(0, 0, -30).Unix(), 10))
	histVals.Set("end_at", strconv.FormatInt(now.Unix(), 10))
	var histResp lbjson.Orders
	if err := cli.Get(ctx, "/v1/trade/order/history", histVals, &histResp); err != nil {
		return nil, c.longbridgeErr(err, false, "")
	}

	byID := map[string]Order{}
	var orderIDs []string
	addOrder := func(raw *lbjson.Order) {
		if raw == nil {
			return
		}
		if symbol != "" && !strings.EqualFold(raw.Symbol, symbol) {
			return
		}
		ord, _ := convertLongbridgeOrder(raw)
		if ord.ID == "" {
			return
		}
		if _, exists := byID[ord.ID]; !exists {
			orderIDs = append(orderIDs, ord.ID)
		}
		byID[ord.ID] = ord
	}
	for _, o := range histResp.Orders {
		addOrder(o)
	}
	for _, o := range todayResp.Orders {
		addOrder(o)
	}
	out := make([]Order, 0, len(orderIDs))
	for _, id := range orderIDs {
		out = append(out, byID[id])
	}
	return out, nil
}

func (c *Client) longbridgePlace(ctx context.Context, r OrderRequest) (Order, error) {
	qty, err := parseWholeShares(r.Amount)
	if err != nil {
		return Order{}, err
	}
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return Order{}, err
	}
	side := "Buy"
	if r.Side == "sell" {
		side = "Sell"
	}
	body := &lbjson.SubmitOrder{
		Symbol:            r.Symbol,
		Side:              side,
		SubmittedQuantity: qty,
		TimeInForce:       "Day",
		Remark:            r.ClientID,
	}
	if r.Type == "market" {
		body.OrderType = "MO"
	} else {
		body.OrderType = "LO"
		body.SubmittedPrice = r.Price
	}
	if strings.HasSuffix(r.Symbol, ".US") {
		body.OutsideRTH = "RTH_ONLY"
	}
	if r.stopLoss != "" || r.takeProfit != "" {
		att := &lbjson.SubmitAttachedParams{
			TimeInForce:       "GTC",
			ActivateOrderType: "MO",
		}
		if strings.HasSuffix(r.Symbol, ".US") {
			att.ActivateRTH = "RTH_ONLY"
		}
		switch {
		case r.stopLoss != "" && r.takeProfit != "":
			att.AttachedOrderType = "BRACKET"
			att.StopLossPrice = r.stopLoss
			att.ProfitTakerPrice = r.takeProfit
		case r.stopLoss != "":
			att.AttachedOrderType = "STOP_LOSS"
			att.StopLossPrice = r.stopLoss
		default:
			att.AttachedOrderType = "PROFIT_TAKER"
			att.ProfitTakerPrice = r.takeProfit
		}
		body.AttachedParams = att
	}
	var resp lbjson.SubmitOrderResponse
	if err := cli.Post(ctx, "/v1/trade/order", body, &resp); err != nil {
		return Order{}, c.longbridgeErr(err, true, r.ClientID)
	}
	if strings.TrimSpace(resp.OrderId) == "" {
		return Order{}, &UnknownOutcome{ClientID: r.ClientID}
	}
	return completeOrder(Order{ID: resp.OrderId, Status: "new", PositionSide: "net"}, r), nil
}

func (c *Client) longbridgeCancel(ctx context.Context, o Order) error {
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return err
	}
	orderID := strings.TrimSpace(o.ID)
	attached := o.Attached
	if orderID == "" && o.ClientID != "" {
		orders, err := c.longbridgeOrders(ctx, o.Symbol, false)
		if err != nil {
			return err
		}
		for _, cur := range orders {
			if cur.ClientID == o.ClientID && cur.ID != "" {
				orderID = cur.ID
				attached = cur.Attached
				break
			}
		}
		if orderID == "" {
			return errors.New("Order ID could not be resolved for cancellation")
		}
	}
	vals := url.Values{"order_id": {orderID}}
	if attached {
		vals.Set("is_attached", "true")
	}
	if err := cli.Delete(ctx, "/v1/trade/order", vals, nil); err != nil {
		return c.longbridgeErr(err, true, cmp.Or(o.ClientID, orderID))
	}
	return nil
}

func (c *Client) longbridgeProtect(ctx context.Context, p Position, triggerPrice, kind, id string) (Order, error) {
	qty, err := parseWholeShares(p.Amount)
	if err != nil {
		return Order{}, err
	}
	cli, ctx, err := c.longbridgeHTTP(ctx)
	if err != nil {
		return Order{}, err
	}
	prefix := "sl:"
	if kind == "take_profit" {
		prefix = "tp:"
	}
	body := &lbjson.SubmitOrder{
		Symbol:            p.Symbol,
		OrderType:         "MIT",
		Side:              "Sell",
		SubmittedQuantity: qty,
		TriggerPrice:      triggerPrice,
		TimeInForce:       "GTC",
		Remark:            prefix + id,
	}
	if strings.HasSuffix(p.Symbol, ".US") {
		body.OutsideRTH = "RTH_ONLY"
	}
	var resp lbjson.SubmitOrderResponse
	if err := cli.Post(ctx, "/v1/trade/order", body, &resp); err != nil {
		return Order{}, c.longbridgeErr(err, true, id)
	}
	if strings.TrimSpace(resp.OrderId) == "" {
		return Order{}, &UnknownOutcome{ClientID: id}
	}
	ord := Order{
		ID:           resp.OrderId,
		ClientID:     id,
		Symbol:       p.Symbol,
		Side:         "sell",
		Type:         kind,
		Amount:       p.Amount,
		TriggerPrice: triggerPrice,
		Status:       "new",
		PositionSide: "net",
		ReduceOnly:   true,
		Algo:         true,
	}
	setExitTrigger(&ord)
	return ord, nil
}
