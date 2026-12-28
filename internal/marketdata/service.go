// Package marketdata owns market data collection, read models, and streams.
package marketdata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/marketdata/binance"
	"github.com/lzqqdy/marketpulse/internal/marketdata/calendar"
	"github.com/lzqqdy/marketpulse/internal/marketdata/expressnews"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/alpha"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/baidu"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/bitget"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/equity"
	"github.com/lzqqdy/marketpulse/internal/marketdata/marketcenter"
	"github.com/lzqqdy/marketpulse/internal/marketdata/requestclient"
	"github.com/lzqqdy/marketpulse/internal/marketdata/store"
	"github.com/lzqqdy/marketpulse/internal/marketdata/stream"
)

var (
	ErrInvalidSymbol = errors.New("invalid symbol")
	ErrInvalidIndex  = errors.New("invalid index")
	ErrInvalidMarket = errors.New("invalid market")
)

// ServeWSUpgrader is the market data WebSocket upgrader used by API adapters.
var ServeWSUpgrader = stream.ServeWSUpgrader

type ProviderStatusResponse = ingest.ProviderStatusResponse
type Snapshot = store.Snapshot
type Quote = store.Quote
type IndexQuote = store.IndexQuote
type AlphaQuote = store.AlphaQuote

// KlineResponse is returned by market kline APIs.
type KlineResponse struct {
	Symbol   string           `json:"symbol"`
	Pair     string           `json:"pair"`
	Interval string           `json:"interval"`
	Candles  []binance.Candle `json:"candles"`
	Source   string           `json:"source"`
}

// MarketDataService is the public boundary consumed by API and future modules.
type MarketDataService interface {
	Start(ctx context.Context)
	Snapshot() Snapshot
	Quote(symbol string) (Quote, bool)
	IndexQuote(id string) (IndexQuote, bool)
	AlphaQuote(id string) (AlphaQuote, bool)
	AddListener(listener store.ChangeListener)
	Version() uint64
	SymbolCount() int
	ProviderStatus() ProviderStatusResponse
	IngestStatus() map[string]string
	StreamClientCount() int
	ServeStreamWS(conn *websocket.Conn, channels string)
	ServeKlineWS(conn *websocket.Conn, symbol string, interval string)
	Klines(symbol string, interval string, limit int) (KlineResponse, error)
	KlinesContext(ctx context.Context, symbol string, interval string, limit int) (KlineResponse, error)
	IndexKlines(id string, interval string, limit int) (KlineResponse, error)
	IndexKlinesContext(ctx context.Context, id string, interval string, limit int) (KlineResponse, error)
	MarketCenter(market string) (marketcenter.CenterResponse, error)
	MarketCenterHeatmap(market, sortKey string) (marketcenter.Heatmap, error)
	ExpressNews(tag string, pn, rn, filterByUserStocks int) (expressnews.Response, error)
	Calendar() (calendar.Response, error)
	CalendarWeek(ctx context.Context, start string) (calendar.Response, error)
}

// Service wires the market data read model, ingestion, and streaming layers.
type Service struct {
	cfg          *config.Config
	store        *store.MarketStore
	streamHub    *stream.StreamHub
	klineHub     *stream.KlineHub
	ingest       *ingest.Service
	marketCenter *marketcenter.Client
	expressNews  *expressnews.Client
	calendar     *calendar.Client
}

// New creates a complete market data service.
func New(cfg *config.Config) *Service {
	st := store.New(cfg.Symbols...)
	return NewWithStore(cfg, st)
}

// NewWithStore creates a service with an injected store for tests.
func NewWithStore(cfg *config.Config, st *store.MarketStore) *Service {
	streamHub := stream.NewStreamHub(st)
	klineHub := stream.NewKlineHub(cfg)
	ingestSvc := ingest.New(cfg, st)
	reporter := ingestSvc.ProviderReporter()
	center := marketcenter.NewClient(ingest.BaiduConfigFrom(cfg), reporter)
	news := expressnews.NewClient(ingest.BaiduConfigFrom(cfg), reporter)
	return &Service{
		cfg:          cfg,
		store:        st,
		streamHub:    streamHub,
		klineHub:     klineHub,
		ingest:       ingestSvc,
		marketCenter: center,
		expressNews:  news,
		calendar:     calendar.NewClient(ingest.BaiduConfigFrom(cfg), reporter),
	}
}

func (s *Service) Start(ctx context.Context) {
	s.ingest.Start(ctx)
	s.calendar.Start(ctx)
	if s.marketCenter != nil {
		s.marketCenter.Start(ctx)
	}
}

func (s *Service) Snapshot() Snapshot {
	return s.store.GetSnapshot()
}

func (s *Service) Quote(symbol string) (Quote, bool) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if symbol == "" {
		return Quote{}, false
	}
	for _, q := range s.Snapshot().Quotes {
		if q.Symbol == symbol {
			return q, true
		}
	}
	return Quote{}, false
}

func (s *Service) IndexQuote(id string) (IndexQuote, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return IndexQuote{}, false
	}
	for _, idx := range s.Snapshot().Indices {
		if idx.ID == id {
			return idx, true
		}
	}
	return IndexQuote{}, false
}

func (s *Service) AlphaQuote(id string) (AlphaQuote, bool) {
	snap := s.Snapshot().Alpha
	return FindAlphaQuote(snap.Indices, snap.Stocks, id)
}

func (s *Service) AddListener(fn store.ChangeListener) {
	s.store.AddListener(fn)
}

func (s *Service) Version() uint64 {
	return s.store.Version()
}

func (s *Service) SymbolCount() int {
	return len(s.cfg.Symbols)
}

func (s *Service) ProviderStatus() ProviderStatusResponse {
	return s.ingest.ProviderStatus()
}

func (s *Service) IngestStatus() map[string]string {
	out := map[string]string{
		"binance_ws":     s.ingest.BinanceStatus(),
		"alpha_poll":     s.ingest.AlphaStatus(),
		"alpha_ws":       s.ingest.AlphaStatus(),
		"last_quote_ms":  formatLastQuote(s.ingest.LastQuoteMs()),
		"last_alpha_ms":  formatLastQuote(s.ingest.LastAlphaMs()),
		"stream_clients": strconv.Itoa(s.StreamClientCount()),
	}
	for k, v := range s.ingest.IngestStatus() {
		out[k] = v
	}
	if s.marketCenter != nil {
		out["market_center"] = s.marketCenter.IngestStatus()
	}
	if s.expressNews != nil {
		out["expressnews"] = s.expressNews.IngestStatus()
	}
	out["calendar"] = s.calendar.Status()
	return out
}

func (s *Service) Calendar() (calendar.Response, error) {
	return s.calendar.Snapshot()
}

func (s *Service) CalendarWeek(ctx context.Context, start string) (calendar.Response, error) {
	return s.calendar.Week(ctx, start)
}

func (s *Service) StreamClientCount() int {
	return s.streamHub.ClientCount()
}

func (s *Service) ServeStreamWS(conn *websocket.Conn, channels string) {
	s.streamHub.ServeWS(conn, channels)
}

func (s *Service) ServeKlineWS(conn *websocket.Conn, symbol string, interval string) {
	s.klineHub.ServeWS(conn, symbol, interval)
}

func (s *Service) Klines(symbol string, interval string, limit int) (KlineResponse, error) {
	return s.KlinesContext(context.Background(), symbol, interval, limit)
}

func (s *Service) KlinesContext(ctx context.Context, symbol string, interval string, limit int) (KlineResponse, error) {
	if err := ctx.Err(); err != nil {
		return KlineResponse{}, err
	}
	client := requestclient.WithContext(ctx, nil)
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if symbol == "" || !s.symbolAllowed(symbol) {
		return KlineResponse{}, ErrInvalidSymbol
	}
	if interval == "" {
		interval = "1h"
	}
	if limit <= 0 {
		limit = binance.DefaultKlineLimit
	}

	pair := binance.SymbolUSDT(symbol)
	source := "binance"
	var candles []binance.Candle
	var err error
	if s.cfg.Alpha.Enabled && s.cfg.IsAlphaBaseSymbol(symbol) {
		source = s.alphaSource()
		if alphaSymbol, ok := s.ingest.AlphaSymbolForBase(symbol); ok {
			pair = alphaSymbol
		}
		if pair == binance.SymbolUSDT(symbol) && s.cfg.Alpha.Provider != "bitget" {
			if alphaSymbol, ok := resolveAlphaPairClient(client, s.cfg, symbol); ok {
				pair = alphaSymbol
			}
		}
		if s.cfg.Alpha.Provider == "bitget" {
			candles, err = bitget.FetchKlines(client, pair, s.cfg.Alpha.ProductType, interval, limit)
			if err != nil && ctx.Err() == nil {
				if fallbackPair, ok := resolveAlphaPairClient(client, s.cfg, symbol); ok {
					if fallbackCandles, fallbackErr := alpha.FetchKlines(client, fallbackPair, interval, limit); fallbackErr == nil {
						pair = fallbackPair
						source = "binance-alpha"
						candles = fallbackCandles
						err = nil
					}
				}
			}
		} else {
			candles, err = alpha.FetchKlines(client, pair, interval, limit)
		}
	} else {
		candles, err = binance.FetchKlinesContext(ctx, symbol, interval, limit)
	}
	if ctx.Err() != nil {
		return KlineResponse{}, ctx.Err()
	}
	if err != nil {
		return KlineResponse{}, err
	}
	return KlineResponse{
		Symbol:   symbol,
		Pair:     pair,
		Interval: interval,
		Candles:  candles,
		Source:   source,
	}, nil
}

func (s *Service) alphaSource() string {
	if s.cfg.Alpha.Provider == "bitget" {
		return "bitget"
	}
	return "binance-alpha"
}

func (s *Service) IndexKlines(id string, interval string, limit int) (KlineResponse, error) {
	return s.IndexKlinesContext(context.Background(), id, interval, limit)
}

func (s *Service) IndexKlinesContext(ctx context.Context, id string, interval string, limit int) (KlineResponse, error) {
	if err := ctx.Err(); err != nil {
		return KlineResponse{}, err
	}
	client := requestclient.WithContext(ctx, nil)
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return KlineResponse{}, ErrInvalidIndex
	}
	def, ok := equity.DefaultIndexByID(id)
	if !ok {
		return KlineResponse{}, ErrInvalidIndex
	}
	if interval == "" {
		interval = "1d"
	}
	if limit <= 0 {
		limit = binance.DefaultKlineLimit
	}

	var candles []binance.Candle
	var source string
	var err error
	if def.HasBaidu() && s.cfg.Ingest.Baidu.IsEnabled() {
		candles, err = baidu.FetchKlines(client, ingest.BaiduConfigFrom(s.cfg), def.BaiduRef(), interval, limit)
		if err == nil && len(candles) > 0 {
			source = "baidu"
		}
	}
	if len(candles) == 0 {
		if ctx.Err() != nil {
			return KlineResponse{}, ctx.Err()
		}
		candles, source, err = equity.FetchCachedEastmoneyKlines(client, def, interval, limit)
		if err != nil {
			return KlineResponse{}, err
		}
	}
	if ctx.Err() != nil {
		return KlineResponse{}, ctx.Err()
	}
	return KlineResponse{
		Symbol:   def.ID,
		Pair:     def.EastmoneySecID,
		Interval: interval,
		Candles:  candles,
		Source:   source,
	}, nil
}

func (s *Service) symbolAllowed(symbol string) bool {
	for _, item := range s.cfg.Symbols {
		if item == symbol {
			return true
		}
	}
	return s.cfg.Alpha.Enabled && s.cfg.IsAlphaBaseSymbol(symbol)
}

func resolveAlphaPair(cfg *config.Config, symbol string) (string, bool) {
	return resolveAlphaPairClient(http.DefaultClient, cfg, symbol)
}

func resolveAlphaPairClient(client *http.Client, cfg *config.Config, symbol string) (string, bool) {
	resolved := alpha.ResolveItems(client, cfg.Alpha.Indices, cfg.Alpha.Stocks, cfg.Alpha.QuoteAsset)
	for _, item := range resolved {
		if item.BaseSymbol == symbol && item.AlphaSymbol != "" {
			return item.AlphaSymbol, true
		}
	}
	return "", false
}

func (s *Service) MarketCenter(market string) (marketcenter.CenterResponse, error) {
	if s.marketCenter == nil {
		return marketcenter.CenterResponse{}, fmt.Errorf("market center unavailable")
	}
	if !s.cfg.Ingest.Baidu.IsEnabled() {
		return marketcenter.CenterResponse{}, fmt.Errorf("baidu: disabled")
	}
	resp, err := s.marketCenter.Center(market)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported market") {
			return marketcenter.CenterResponse{}, ErrInvalidMarket
		}
		return marketcenter.CenterResponse{}, err
	}
	return resp, nil
}

func (s *Service) MarketCenterHeatmap(market, sortKey string) (marketcenter.Heatmap, error) {
	if s.marketCenter == nil {
		return marketcenter.Heatmap{}, fmt.Errorf("market center unavailable")
	}
	if !s.cfg.Ingest.Baidu.IsEnabled() {
		return marketcenter.Heatmap{}, fmt.Errorf("baidu: disabled")
	}
	resp, err := s.marketCenter.Heatmap(market, sortKey)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported market") {
			return marketcenter.Heatmap{}, ErrInvalidMarket
		}
		return marketcenter.Heatmap{}, err
	}
	return resp, nil
}

func (s *Service) ExpressNews(tag string, pn, rn, filterByUserStocks int) (expressnews.Response, error) {
	if s.expressNews == nil {
		return expressnews.Response{}, fmt.Errorf("express news unavailable")
	}
	tag = expressnews.NormalizeTag(tag)
	// Crypto tab uses Odaily and does not require Baidu.
	if tag != expressnews.TagCrypto && !s.cfg.Ingest.Baidu.IsEnabled() {
		return expressnews.Response{}, expressnews.ErrDisabled
	}
	return s.expressNews.List(tag, pn, rn, filterByUserStocks)
}

func formatLastQuote(ms int64) string {
	if ms == 0 {
		return "never"
	}
	return time.UnixMilli(ms).Format(time.RFC3339)
}
