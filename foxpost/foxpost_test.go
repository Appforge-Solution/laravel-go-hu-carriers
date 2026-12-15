package foxpost_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	hu "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/foxpost"
)

func TestFoxpost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/points" {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Api-key") != "" {
				t.Error("credentials on public feed")
			}
			fmt.Fprint(w, `[{"operator_id":"hu1","place_id":2,"country":"hu","city":" Győr","zip":"9000"},{"operator_id":"hu2","closeDate":"2024-01-01"},{"operator_id":"hu3","allowed2":"C2C"}]`)
			return
		}
		name, password, ok := r.BasicAuth()
		if !ok || name != "user" || password != "test" || r.Header.Get("Api-key") != "fixture" {
			t.Error("authentication missing")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/parcel":
			var rows []struct {
				RecipientPhone, Destination, Size             string
				COD                                           int
				RecipientAddress, RecipientZip, RecipientCity string
			}
			if json.NewDecoder(r.Body).Decode(&rows) != nil || len(rows) != 1 {
				t.Error("bad request")
				return
			}
			item := rows[0]
			if item.RecipientPhone != "+36200000000" || item.COD != 100 || item.Size != "XS" {
				t.Errorf("bad item %+v", item)
			}
			if item.Destination == "" {
				if item.RecipientZip != "9000" || item.RecipientCity != "Győr" || item.RecipientAddress != "Fő út 1" {
					t.Error("bad home address")
				}
				fmt.Fprint(w, `[{"errors":[{"code":"DENIED"}]}]`)
				return
			}
			if item.Destination != "hu1" || item.RecipientAddress != "" {
				t.Error("bad locker")
			}
			fmt.Fprint(w, `{"parcels":[{"clFoxId":"CLFOX1"}]}`)
		case "POST /api/label/A6":
			var ids []string
			if r.Header.Get("Accept") != "application/pdf" ||
				json.NewDecoder(r.Body).Decode(&ids) != nil ||
				len(ids) != 1 ||
				ids[0] != "CLFOX1" {
				t.Error("wrong label")
			}
			fmt.Fprint(w, "%PDF-test")
		case "GET /api/tracking/tracks/CLFOX1":
			fmt.Fprint(w, `{"traces":[{"status":"OPERIN","statusDate":"2026-07-10T12:00:00","longName":"Ready"},{"status":"CREATE","createdAt":"2026-07-09T12:00:00.123Z"}]}`)
		case "DELETE /api/parcel/CLFOX1":
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer server.Close()
	c := foxpost.New(foxpost.Config{Username: "user", Password: "test", APIKey: "fixture", BaseURL: server.URL, FeedURL: server.URL + "/points"})
	ctx := t.Context()
	points, err := c.PickupPoints(ctx)
	if err != nil || len(points) != 1 || points[0].City != "Győr" || !points[0].Locker {
		t.Fatal(points, err)
	}
	r := hu.Address{Name: "Example", Phone: "06 (20) 000-0000", Email: "test@example.invalid", Street: "Fő út", HouseNumber: "1", City: "Győr", Postcode: "9000"}
	req := hu.NewParcel("reference").To(r).WithCOD(100).Weighing(300).WithSize("XS")
	p, err := c.CreateParcel(ctx, req.At(points[0]))
	if err != nil || p.TrackingNumber != "CLFOX1" || p.ID != p.TrackingNumber {
		t.Fatal(p, err)
	}
	label, err := c.GetLabel(ctx, p.ID)
	if err != nil || string(label) != "%PDF-test" {
		t.Fatal(err)
	}
	events, err := c.Track(ctx, p.TrackingNumber)
	if err != nil ||
		len(events) != 2 ||
		events[0].At.UTC().Hour() != 10 ||
		events[0].Description != "Ready" ||
		events[0].Status != hu.ReadyForPickup {
		t.Fatal(events, err)
	}
	if err := c.DeleteParcel(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	var failure *hu.Error
	if _, err := c.CreateParcel(ctx, req); !errors.As(err, &failure) || failure.Code != "DENIED" {
		t.Fatal(err)
	}
}

func TestPhone(t *testing.T) {
	for _, s := range []string{"06 20 000 0000", "0036200000000", "+36 (20) 000-0000", "36200000000", "200000000"} {
		if got, err := foxpost.NormalizePhone(s); err != nil || got != "+36200000000" {
			t.Error(s, got, err)
		}
	}
	for _, s := range []string{"", "06 20 00", "06100000000", "x200000000", "+44200000000"} {
		if _, err := foxpost.NormalizePhone(s); !errors.Is(err, hu.ErrInvalidRequest) {
			t.Error(s, err)
		}
	}
}

func TestStatus(t *testing.T) {
	for code, want := range map[string]hu.Status{"create": hu.LabelCreated, "HDCOURIER": hu.OutForDelivery, "SORTOUT": hu.InTransit, "RECEIVE": hu.Delivered, "BACKTOSENDER": hu.Returned, "HDUNDELIVERABLE": hu.Exception, "?": hu.Unknown} {
		if foxpost.MapStatus(code) != want {
			t.Error(code)
		}
	}
}
