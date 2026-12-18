package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Gpay-Remit/gpay-remit/config"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// fakeSorobanRPC answers getEvents with one event when resuming from cursor
// "c0", and records the cursor it was asked for.
func fakeSorobanRPC(t *testing.T, gotCursor chan<- string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Pagination struct {
					Cursor string `json:"cursor"`
				} `json:"pagination"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var result interface{}
		switch req.Method {
		case "getLatestLedger":
			result = map[string]interface{}{"sequence": 100}
		case "getEvents":
			gotCursor <- req.Params.Pagination.Cursor
			result = map[string]interface{}{
				"events": []map[string]interface{}{{
					"id":          "evt-1",
					"pagingToken": "c1",
					"ledger":      101,
					"contractId":  "CESCROW",
					"type":        "contract",
					"topic":       []string{"AAAA"},
					"value":       "AAAB",
				}},
			}
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
}

func TestContractEventsStreamsFromCursor(t *testing.T) {
	gotCursor := make(chan string, 4)
	rpc := fakeSorobanRPC(t, gotCursor)
	defer rpc.Close()

	cfg := &config.Config{EscrowContractID: "CESCROW", SorobanRPCURL: rpc.URL}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/ws/contract-events", NewContractEventsHandler(cfg).ServeWS)
	srv := httptest.NewServer(router)
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/contract-events?cursor=c0"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	if cursor := <-gotCursor; cursor != "c0" {
		t.Fatalf("expected upstream to resume from c0, got %q", cursor)
	}

	var first StreamMessage
	if err := conn.ReadJSON(&first); err != nil {
		t.Fatalf("read event: %v", err)
	}
	if first.Type != "event" || first.Event == nil || first.Event.ID != "evt-1" {
		t.Fatalf("unexpected first message: %+v", first)
	}

	var second StreamMessage
	if err := conn.ReadJSON(&second); err != nil {
		t.Fatalf("read cursor: %v", err)
	}
	if second.Type != "cursor" || second.Cursor != "c1" {
		t.Fatalf("expected cursor c1 after the event, got %+v", second)
	}
}

func TestContractEventsRejectsUnknownContract(t *testing.T) {
	cfg := &config.Config{EscrowContractID: "CESCROW"}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/ws/contract-events", NewContractEventsHandler(cfg).ServeWS)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/ws/contract-events?contract_id=COTHER")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unconfigured contract, got %d", resp.StatusCode)
	}
}
