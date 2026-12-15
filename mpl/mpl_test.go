package mpl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

func testClient(host string) *Client {
	return New(Config{BaseURL: host, FeedURL: host, ClientID: "app", ClientSecret: "sample", AccountingCode: "42", APIKey: "fixture", AccountNumber: "account"})
}

func TestMPL(t *testing.T) {
	var tokens atomic.Int32
	var ids sync.Map
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/PostInfo_") {
			if r.Header.Get("Authorization") != "" || r.Header.Get("X-API-Key") != "" {
				t.Error("private headers on public feed")
			}
			fmt.Fprint(w, `<postInfo><post zipCode="1010"><ID>123</ID><name>Test site</name><city>Budapest</city><street><name>Fő</name><type>utca</type><houseNumber>1</houseNumber></street></post></postInfo>`)
			return
		}
		if r.URL.Path == "/oauth2/token" {
			tokens.Add(1)
			name, pass, ok := r.BasicAuth()
			if !ok || name != "app" || pass != "sample" || r.Method != "POST" || r.FormValue("grant_type") != "client_credentials" {
				t.Error("invalid token request")
			}
			fmt.Fprint(w, `{"access_token":"sample","expires_in":"1800"}`)
			return
		}
		id := r.Header.Get("X-Request-ID")
		if _, loaded := ids.LoadOrStore(id, true); loaded || len(id) != 36 || id[14] != '4' {
			t.Error("invalid or duplicate request ID")
		}
		if r.Header.Get("Authorization") != "Bearer sample" || r.Header.Get("X-Accounting-Code") != "42" || r.Header.Get("X-API-Key") != "fixture" {
			t.Error("missing business headers")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /v2/mplapi/shipments":
			var rows []struct {
				OrderID, PaymentMode, PackageRetention string
				Sender                                 struct{ Agreement, AccountNo string }
				Recipient                              struct {
					Address struct{ ParcelPickupSite string }
				}
				Item []struct {
					Weight   struct{ Value, Unit string }
					Services struct{ Basic, DeliveryMode, COD string }
				}
			}
			if json.NewDecoder(r.Body).Decode(&rows) != nil || len(rows) != 1 || len(rows[0].Item) != 1 {
				t.Error("invalid request")
				return
			}
			row := rows[0]
			item := row.Item[0]
			if row.Sender.Agreement != "42" ||
				row.Sender.AccountNo != "account" ||
				row.PaymentMode != "UV_AT" ||
				row.PackageRetention != "5" ||
				item.Weight.Value != "345" ||
				item.Weight.Unit != "g" ||
				item.Services.Basic != "A_175_UZL" ||
				item.Services.DeliveryMode != "CS" ||
				item.Services.COD != "500" ||
				row.Recipient.Address.ParcelPickupSite != "Test site" {
				t.Errorf("bad shipment %+v", row)
			}
			fmt.Fprint(w, `[{"trackingNumber":"ABC","label":"JVBERi0="}]`)
		case "GET /v2/mplapi/shipments/label":
			if r.URL.Query().Get("trackingNumber") != "ABC" || r.URL.Query().Get("labelType") != "A6" {
				t.Error("wrong label query")
			}
			fmt.Fprint(w, `{"label":"JVBERi0="}`)
		case "POST /v2/nyomkovetes/registered":
			var q struct {
				IDs             []string
				State, Language string
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil ||
				len(q.IDs) != 1 ||
				q.IDs[0] != "ABC" ||
				q.State != "all" ||
				q.Language != "hu" {
				t.Error("wrong tracking query")
			}
			fmt.Fprint(w, `{"trackAndTrace":[{"c1":"ABC","c43":1,"c11":"20260101","c12":"140000"},{"c1":"ABC","c43":"4","c9":"Átvehető","c11":"20260102","c12":"10:05:00","c13":"Győr"}]}`)
		case "POST /v2/mplapi/shipments/close":
			var q map[string]bool
			if json.NewDecoder(r.Body).Decode(&q) != nil || !q["checkList"] || !q["checkListWithPrice"] {
				t.Error("wrong manifest request")
			}
			fmt.Fprint(w, `[{"manifest":"JVBERi0=","trackingNrPrices":[{"trackingNumber":"ABC","price":"1990.50"}]}]`)
		case "DELETE /v2/mplapi/shipments/ABC":
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	c := testClient(server.URL)
	ctx := t.Context()
	points, err := c.PickupPoints(ctx)
	if err != nil || len(points) != 2 || points[0].Locker || !points[1].Locker || points[0].Street != "Fő utca 1" {
		t.Fatal(points, err)
	}
	sender := parcel.Address{Name: "Warehouse", Street: "Fő út 1", City: "Győr", Postcode: "9000"}
	req := parcel.NewParcel("order").From(sender).To(parcel.Address{Name: "Test User"}).At(points[1]).WithCOD(500).Weighing(345)
	p, err := c.CreateParcel(ctx, req)
	if err != nil || p.ID != "ABC" || string(p.Label) != "%PDF-" {
		t.Fatal(p, err)
	}
	data, err := c.GetLabel(ctx, p.ID)
	if err != nil || string(data) != "%PDF-" {
		t.Fatal(err)
	}
	events, err := c.Track(ctx, p.TrackingNumber)
	if err != nil ||
		len(events) != 2 ||
		events[0].Status != parcel.ReadyForPickup ||
		events[0].At.UTC().Hour() != 9 ||
		events[1].Status != parcel.LabelCreated {
		t.Fatal(events, err)
	}
	manifest, err := c.CloseShipments(ctx)
	if err != nil || string(manifest.PDF) != "%PDF-" || len(manifest.Prices) != 1 || manifest.Prices[0].Price != "1990.50" {
		t.Fatal(manifest, err)
	}
	if err := c.DeleteParcel(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 1 {
		t.Error("token not reused")
	}
}

func TestConcurrentRefresh(t *testing.T) {
	var tokens atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens.Add(1)
		fmt.Fprint(w, `{"access_token":"sample","expires_in":120}`)
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	for round := int32(1); round <= 2; round++ {
		start := time.Now()
		var wg sync.WaitGroup
		for range 24 {
			wg.Go(func() {
				if token, err := c.accessToken(t.Context()); err != nil || token != "sample" {
					t.Error(token, err)
				}
			})
		}
		wg.Wait()
		if tokens.Load() != round || c.expiry.Before(start.Add(107*time.Second)) || c.expiry.After(time.Now().Add(109*time.Second)) {
			t.Fatal(tokens.Load(), c.expiry)
		}
		c.expiry = time.Now().Add(-time.Second)
	}
}

func TestCancelledRefreshWaiter(t *testing.T) {
	c := testClient("")
	c.refreshing = make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.accessToken(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestUnauthorizedDoesNotReplay(t *testing.T) {
	var calls, tokens atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth2/token" {
			tokens.Add(1)
			fmt.Fprint(w, `{"access_token":"sample","expires_in":1800}`)
			return
		}
		calls.Add(1)
		http.Error(w, "sensitive", 401)
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	for range 2 {
		err := c.DeleteParcel(t.Context(), "ABC")
		var e *parcel.Error
		if !errors.As(err, &e) || e.HTTPStatus != 401 || !errors.Is(err, parcel.ErrRejected) || strings.Contains(err.Error(), "sensitive") {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 || tokens.Load() != 2 {
		t.Fatal(calls.Load(), tokens.Load())
	}
}

func TestStatus(t *testing.T) {
	for _, tc := range []struct {
		category, desc string
		want           parcel.Status
	}{
		{"1", "Felvéve", parcel.InTransit}, {"4", "Kézbesítés alatt", parcel.OutForDelivery}, {"4", "Sikertelen", parcel.Exception}, {"5", "Visszakézbesítve", parcel.Returned}, {"5", "Utánvét", parcel.Unknown}, {"5", "Delivered", parcel.Delivered}, {"?", "", parcel.Unknown},
	} {
		if MapStatus(tc.category, tc.desc) != tc.want {
			t.Error(tc)
		}
	}
}
