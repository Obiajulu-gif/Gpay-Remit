package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Gpay-Remit/gpay-remit/config"
	"github.com/Gpay-Remit/gpay-remit/logger"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Real-time contract events (#535). The handler polls Stellar RPC getEvents
// for one configured contract and streams each event over a WebSocket. The
// client resumes from a cursor, so a reconnect does not replay or skip
// events.

const (
	contractEventsPageLimit   = 100
	contractEventsPollEvery   = 5 * time.Second
	contractEventsWriteWait   = 10 * time.Second
	contractEventsPongWait    = 60 * time.Second
	contractEventsPingEvery   = 25 * time.Second
	contractEventsMinBackoff  = time.Second
	contractEventsMaxBackoff  = 30 * time.Second
	contractEventsRPCTimeout  = 15 * time.Second
	contractEventsMaxRespSize = 4 << 20
)

// ContractEvent is one event as returned by Soroban RPC getEvents. Fields
// are passed through unchanged so clients can decode the XDR topic and value.
type ContractEvent struct {
	ID                       string   `json:"id"`
	PagingToken              string   `json:"pagingToken"`
	Ledger                   uint32   `json:"ledger"`
	LedgerClosedAt           string   `json:"ledgerClosedAt"`
	ContractID               string   `json:"contractId"`
	Type                     string   `json:"type"`
	Topic                    []string `json:"topic"`
	Value                    string   `json:"value"`
	TxHash                   string   `json:"txHash"`
	InSuccessfulContractCall bool     `json:"inSuccessfulContractCall"`
}

// StreamMessage is the envelope sent to WebSocket clients.
type StreamMessage struct {
	Type    string         `json:"type"`
	Event   *ContractEvent `json:"event,omitempty"`
	Cursor  string         `json:"cursor,omitempty"`
	Message string         `json:"message,omitempty"`
}

// sorobanRPC is the subset of Soroban RPC the stream needs.
type sorobanRPC struct {
	url    string
	client *http.Client
}

type rpcRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int         `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcEnvelope struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type eventFilter struct {
	Type        string   `json:"type"`
	ContractIDs []string `json:"contractIds"`
}

type eventPagination struct {
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit"`
}

type getEventsParams struct {
	StartLedger uint32          `json:"startLedger,omitempty"`
	Filters     []eventFilter   `json:"filters"`
	Pagination  eventPagination `json:"pagination"`
}

type getEventsResult struct {
	Events []ContractEvent `json:"events"`
}

type latestLedgerResult struct {
	Sequence uint32 `json:"sequence"`
}

func (r *sorobanRPC) call(ctx context.Context, method string, params interface{}, out interface{}) error {
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("soroban rpc %s returned HTTP %d", method, resp.StatusCode)
	}
	var env rpcEnvelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, contractEventsMaxRespSize)).Decode(&env); err != nil {
		return err
	}
	if env.Error != nil {
		return fmt.Errorf("soroban rpc %s: %s", method, env.Error.Message)
	}
	if len(env.Result) == 0 {
		return fmt.Errorf("soroban rpc %s: empty result", method)
	}
	return json.Unmarshal(env.Result, out)
}

// LatestLedger returns the sequence of the most recent closed ledger.
func (r *sorobanRPC) LatestLedger(ctx context.Context) (uint32, error) {
	var out latestLedgerResult
	if err := r.call(ctx, "getLatestLedger", nil, &out); err != nil {
		return 0, err
	}
	return out.Sequence, nil
}

// GetEvents returns one page of events for contractID. With a cursor it resumes
// after that event; otherwise it starts at startLedger.
func (r *sorobanRPC) GetEvents(ctx context.Context, contractID, cursor string, startLedger uint32) ([]ContractEvent, error) {
	params := getEventsParams{
		Filters:    []eventFilter{{Type: "contract", ContractIDs: []string{contractID}}},
		Pagination: eventPagination{Cursor: cursor, Limit: contractEventsPageLimit},
	}
	if cursor == "" {
		params.StartLedger = startLedger
	}
	var out getEventsResult
	if err := r.call(ctx, "getEvents", params, &out); err != nil {
		return nil, err
	}
	return out.Events, nil
}

// ContractEventsHandler serves the /ws/contract-events endpoint.
type ContractEventsHandler struct {
	cfg      *config.Config
	rpc      *sorobanRPC
	upgrader websocket.Upgrader
}

func NewContractEventsHandler(cfg *config.Config) *ContractEventsHandler {
	origins := cfg.CORSAllowedOrigins
	return &ContractEventsHandler{
		cfg: cfg,
		rpc: &sorobanRPC{
			url:    cfg.SorobanRPCURL,
			client: &http.Client{Timeout: contractEventsRPCTimeout},
		},
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true // non-browser clients send no Origin
				}
				for _, allowed := range origins {
					if origin == allowed {
						return true
					}
				}
				return false
			},
		},
	}
}

// allowedContract reports whether id is one of the contracts this backend
// is configured to stream.
func (h *ContractEventsHandler) allowedContract(id string) bool {
	if id == "" {
		return false
	}
	return id == h.cfg.EscrowContractID || id == h.cfg.ContractID
}

// ServeWS upgrades the request and streams events for ?contract_id=... from
// ?cursor=... (optional). Without a cursor, the stream starts at the latest
// ledger. The default contract is the configured escrow contract.
func (h *ContractEventsHandler) ServeWS(c *gin.Context) {
	contractID := c.Query("contract_id")
	if contractID == "" {
		contractID = h.cfg.EscrowContractID
	}
	if !h.allowedContract(contractID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contract_id is not a configured contract"})
		return
	}

	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		// Upgrade has already written the HTTP error response.
		return
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	h.stream(ctx, cancel, conn, contractID, c.Query("cursor"))
}

// stream runs the poll loop until the client goes away. Upstream errors are
// reported to the client and retried with backoff, never closing the socket.
func (h *ContractEventsHandler) stream(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, contractID, cursor string) {
	conn.SetReadDeadline(time.Now().Add(contractEventsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(contractEventsPongWait))
	})
	go func() {
		// Reading is what processes control frames. A read error means the
		// client is gone, so stop the loop.
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	var startLedger uint32
	backoff := contractEventsMinBackoff
	lastPing := time.Now()

	for {
		if ctx.Err() != nil {
			return
		}
		if time.Since(lastPing) >= contractEventsPingEvery {
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(contractEventsWriteWait)); err != nil {
				return
			}
			lastPing = time.Now()
		}

		if cursor == "" && startLedger == 0 {
			seq, err := h.rpc.LatestLedger(ctx)
			if err != nil {
				if !h.reportAndWait(ctx, conn, err, &backoff) {
					return
				}
				continue
			}
			startLedger = seq
		}

		events, err := h.rpc.GetEvents(ctx, contractID, cursor, startLedger)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !h.reportAndWait(ctx, conn, err, &backoff) {
				return
			}
			continue
		}
		backoff = contractEventsMinBackoff

		for i := range events {
			ev := events[i]
			if err := h.send(conn, StreamMessage{Type: "event", Event: &ev}); err != nil {
				return
			}
			if ev.PagingToken != "" {
				cursor = ev.PagingToken
			}
		}
		if len(events) > 0 {
			if err := h.send(conn, StreamMessage{Type: "cursor", Cursor: cursor}); err != nil {
				return
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(contractEventsPollEvery):
		}
	}
}

// reportAndWait tells the client the upstream failed and waits out the
// current backoff. It returns false if the client went away meanwhile.
func (h *ContractEventsHandler) reportAndWait(ctx context.Context, conn *websocket.Conn, cause error, backoff *time.Duration) bool {
	logger.Log.WithField("error", cause).Warn("contract events upstream error")
	if err := h.send(conn, StreamMessage{Type: "error", Message: "upstream unavailable, retrying"}); err != nil {
		return false
	}
	wait := *backoff
	*backoff *= 2
	if *backoff > contractEventsMaxBackoff {
		*backoff = contractEventsMaxBackoff
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

func (h *ContractEventsHandler) send(conn *websocket.Conn, msg StreamMessage) error {
	if err := conn.SetWriteDeadline(time.Now().Add(contractEventsWriteWait)); err != nil {
		return err
	}
	return conn.WriteJSON(msg)
}
