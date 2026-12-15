package packeta_test

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hu "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/packeta"
)

func TestPacketa(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if r.Header.Get("Authorization") != "" || r.URL.Query().Get("country") != "hu" {
				t.Error("invalid feed request")
			}
			switch r.URL.Path {
			case "/v5/fixture/branch/json":
				fmt.Fprint(w, `{"data":[{"id":123,"country":"hu","zip":"10 10","status":{"statusId":"1"}},{"id":444,"country":"sk"}]}`)
			case "/v5/fixture/box/json":
				fmt.Fprint(w, `[{"id":"456","country":"HU"},{"id":"789","country":"hu","status":{"statusId":2}}]`)
			default:
				t.Error(r.URL.Path)
			}
			return
		}
		var req struct {
			XMLName  xml.Name
			Password string `xml:"apiPassword"`
			ID       string `xml:"packetId"`
			Format   string `xml:"format"`
			Number   string `xml:"packetAttributes>number"`
			Weight   string `xml:"packetAttributes>weight"`
			Point    string `xml:"packetAttributes>addressId"`
			Sender   string `xml:"packetAttributes>eshop"`
			Value    int    `xml:"packetAttributes>value"`
			COD      int    `xml:"packetAttributes>cod"`
		}
		if r.Method != "POST" ||
			r.URL.Path != "/api/rest" ||
			r.Header.Get("Content-Type") != "application/xml" ||
			xml.NewDecoder(r.Body).Decode(&req) != nil ||
			req.Password != "sample&<>" {
			t.Error("bad XML request")
		}
		if req.ID == "404" {
			fmt.Fprint(w, `<response><status>fault</status><fault>PacketFault</fault><string>private</string></response>`)
			return
		}
		if req.XMLName.Local != "createPacket" && req.ID != "123" {
			t.Error("bad packet ID")
		}
		fmt.Fprint(w, "<response><status>ok</status>")
		switch req.XMLName.Local {
		case "createPacket":
			if req.Number != "R&1" ||
				req.Weight != "1.005" ||
				req.Point != "456" ||
				req.Sender != "Webshop" ||
				req.Value != 1250 ||
				req.COD != 500 {
				t.Error("wrong parcel")
			}
			fmt.Fprint(w, "<result><id>123</id><barcode>Z123</barcode></result>")
		case "packetLabelPdf":
			if req.Format != "A6 on A6" {
				t.Error("wrong label format")
			}
			fmt.Fprint(w, "<result>JVBERi0=</result>")
		case "packetTracking":
			fmt.Fprint(w, "<result><record><statusCode>7</statusCode><dateTime>2026-01-05T13:00:00</dateTime><statusText>Delivered</statusText></record></result>")
		case "cancelPacket":
		default:
			t.Error(req.XMLName.Local)
		}
		fmt.Fprint(w, "</response>")
	}))
	defer server.Close()
	c := packeta.New(packeta.Config{APIPassword: "sample&<>", APIKey: "fixture", Sender: "Webshop", BaseURL: server.URL, FeedURL: server.URL})
	ctx := t.Context()
	points, err := c.PickupPoints(ctx)
	if err != nil || len(points) != 2 || !points[1].Locker || points[0].Postcode != "1010" {
		t.Fatal(points, err)
	}
	req := hu.NewParcel("R&1").To(hu.Address{FirstName: "Test", LastName: "User", Email: "test@example.invalid"}).At(points[1]).WithValue(1250).WithCOD(500).Weighing(1005)
	if _, err := c.CreateParcel(ctx, req.WithCOD(501)); !errors.Is(err, hu.ErrInvalidRequest) {
		t.Fatal(err)
	}
	p, err := c.CreateParcel(ctx, req)
	if err != nil || p.TrackingNumber != "Z123" || p.ID != "123" {
		t.Fatal(p, err)
	}
	pdf, err := c.GetLabel(ctx, p.ID)
	if err != nil || string(pdf) != "%PDF-" {
		t.Fatal(err)
	}
	events, err := c.Track(ctx, p.TrackingNumber)
	if err != nil || len(events) != 1 || events[0].Status != hu.Delivered || events[0].At.UTC().Hour() != 12 {
		t.Fatal(events, err)
	}
	if err := c.DeleteParcel(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	var failure *hu.Error
	if err := c.DeleteParcel(ctx, "404"); !errors.As(err, &failure) || failure.Code != "PacketFault" || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}

func TestInvalidResponse(t *testing.T) {
	for _, body := range []string{"<!DOCTYPE response><response><status>ok</status></response>", "<response><status>ok</status><result>YWJj</result></response>", "<broken>"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		c := packeta.New(packeta.Config{BaseURL: srv.URL, APIPassword: "fixture"})
		_, err := c.GetLabel(t.Context(), "1")
		srv.Close()
		if !errors.Is(err, hu.ErrInvalidResponse) {
			t.Error(body, err)
		}
	}
}

func TestStatus(t *testing.T) {
	for code, want := range map[string]hu.Status{"1": hu.LabelCreated, "5": hu.ReadyForPickup, "2": hu.InTransit, "11": hu.Cancelled, "10": hu.Returned, "17": hu.Exception, "?": hu.Unknown} {
		if packeta.MapStatus(code) != want {
			t.Error(code)
		}
	}
}
