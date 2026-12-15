package gls_test

import (
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	hu "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/gls"
)

func TestMyGLS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/points" {
			if r.Method != "GET" || r.Header.Get("Authorization") != "" {
				t.Error("expected public feed")
			}
			fmt.Fprint(w, `{"items":[{"id":"HU1","name":"Locker","type":"parcel-locker","contact":{"postalCode":1010,"address":"Fő út 9/A","city":"Budapest"}},{"id":"HU2","isActive":false}]}`)
			return
		}
		var req struct {
			Username, TypeOfPrinter        string
			Password                       [64]byte
			ClientNumberList, ParcelIdList []int
			ParcelNumber                   int
			ParcelList                     []struct {
				PickupDate, CODCurrency string
				CODAmount               int
				DeliveryAddress         struct{ Street, HouseNumber string }
				ServiceList             []struct {
					Code         string
					PSDParameter struct{ StringValue string }
				}
			}
		}
		if r.Method != "POST" ||
			json.NewDecoder(r.Body).Decode(&req) != nil ||
			req.Username != "test" ||
			req.Password != sha512.Sum512([]byte("sample")) ||
			len(req.ClientNumberList) != 1 ||
			req.ClientNumberList[0] != 42 {
			t.Error("invalid authentication")
		}
		switch strings.TrimPrefix(r.URL.Path, "/ParcelService.svc/json/") {
		case "PrintLabels":
			if len(req.ParcelList) != 1 {
				t.Error("parcel missing")
				return
			}
			item := req.ParcelList[0]
			if req.TypeOfPrinter != "Thermo" ||
				item.PickupDate != "/Date(1000)/" ||
				item.CODAmount != 1500 ||
				item.CODCurrency != "HUF" ||
				item.DeliveryAddress.Street != "Fő út" ||
				item.DeliveryAddress.HouseNumber != "9/A" ||
				len(item.ServiceList) != 1 ||
				item.ServiceList[0].PSDParameter.StringValue != "HU1" {
				t.Errorf("wrong parcel: %+v", item)
			}
			fmt.Fprint(w, `{"PrintLabelsInfoList":[{"ParcelId":123,"ParcelNumber":9007199254740993}],"Labels":[37,80,68,70,45]}`)
		case "GetPrintedLabels":
			if len(req.ParcelIdList) != 1 || req.ParcelIdList[0] != 123 || req.TypeOfPrinter != "Thermo" {
				t.Error("bad label request")
			}
			fmt.Fprint(w, `{"Labels":"JVBERi0="}`)
		case "GetParcelStatuses":
			if req.ParcelNumber != 9007199254740993 {
				t.Error("lost tracking number precision")
			}
			fmt.Fprint(w, `{"ParcelStatusList":[{"StatusCode":"04","StatusDate":"/Date(1000+0200)/"},{"StatusCode":5,"StatusDate":"/Date(2000)/","DepotCity":"Győr"}]}`)
		case "DeleteLabels":
			if len(req.ParcelIdList) != 1 {
				t.Error("parcel ID missing")
				return
			}
			switch req.ParcelIdList[0] {
			case 123:
				fmt.Fprint(w, `{"SuccessfullyDeletedList":[{"ParcelId":123}]}`)
			case 124:
				fmt.Fprint(w, `{"DeleteLabelsErrorList":[{"ErrorCode":6}]}`)
			default:
				fmt.Fprint(w, `{}`)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := gls.New(gls.Config{BaseURL: srv.URL, FeedURL: srv.URL + "/points", Username: "test", Password: "sample", ClientNumber: 42, Printer: gls.Thermo})
	ctx := t.Context()
	points, err := c.PickupPoints(ctx)
	if err != nil || len(points) != 1 || !points[0].Locker || points[0].Postcode != "1010" {
		t.Fatal(points, err)
	}
	sender := hu.Address{Name: "Warehouse", Street: "Fő út 1", City: "Győr", Postcode: "9000"}
	req := hu.NewParcel("order").From(sender).To(hu.Address{Name: "Test User"}).At(points[0]).WithCOD(1500).Weighing(300)
	req.PickupDate = time.Unix(1, 0)
	p, err := c.CreateParcel(ctx, req)
	if err != nil || p.ID != "123" || string(p.Label) != "%PDF-" {
		t.Fatal(p, err)
	}
	label, err := c.GetLabel(ctx, p.ID)
	if err != nil || string(label) != "%PDF-" {
		t.Fatal(string(label), err)
	}
	events, err := c.Track(ctx, p.TrackingNumber)
	if err != nil ||
		len(events) != 2 ||
		events[0].Status != hu.Delivered ||
		events[1].Status != hu.OutForDelivery ||
		events[0].Location != "Győr" {
		t.Fatal(events, err)
	}
	if err := c.DeleteParcel(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	var failure *hu.Error
	if err := c.DeleteParcel(ctx, "124"); !errors.As(err, &failure) || failure.Code != "6" || !errors.Is(err, hu.ErrRejected) {
		t.Fatal(err)
	}
	if err := c.DeleteParcel(ctx, "125"); !errors.Is(err, hu.ErrInvalidResponse) {
		t.Fatal("unconfirmed deletion", err)
	}
}

func TestWCFDate(t *testing.T) {
	for input, want := range map[string]int64{"/Date(0)/": 0, `\/Date(1700000000123+0100)\/`: 1700000000123, "/Date(-1-0400)/": -1} {
		got, err := gls.ParseWCFDate(input)
		if err != nil || got.UnixMilli() != want || gls.FormatWCFDate(got) != fmt.Sprintf("/Date(%d)/", want) {
			t.Error(input, got, err)
		}
	}
	for _, bad := range []string{"", "/Date(x)/", "/Date(100+12)/", "/Date(9999999999999999999999)/"} {
		if _, err := gls.ParseWCFDate(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestSplitStreet(t *testing.T) {
	for input, want := range map[string][2]string{
		"Fő utca 12.":         {"Fő utca", "12"},
		"Március 15. tér 4/B": {"Március 15. tér", "4/B"},
		"Váci út 8-10":        {"Váci út", "8-10"},
		"Duna sétány":         {"Duna sétány", ""},
	} {
		street, n := gls.SplitStreet(input)
		if [2]string{street, n} != want {
			t.Error(input, street, n)
		}
	}
}

func TestSplitStreetFull(t *testing.T) {
	for input, want := range map[string][3]string{
		"Fő u. 5. 2/7":           {"Fő u.", "5", "2/7"},
		"Fő utca 5. 2. em. 7.":   {"Fő utca", "5", "2. em. 7."},
		"Andrássy út 60. III/12": {"Andrássy út", "60", "III/12"},
		"FŐ UTCA 12. 1/4":        {"FŐ UTCA", "12", "1/4"},
		"Március 15. tér 4/B":    {"Március 15. tér", "4/B", ""},
		"Duna sétány":            {"Duna sétány", "", ""},
	} {
		street, n, info := gls.SplitStreetFull(input)
		if [3]string{street, n, info} != want {
			t.Errorf("%q => (%q, %q, %q), want %q", input, street, n, info, want)
		}
	}
}

func TestStatus(t *testing.T) {
	for code, want := range map[string]hu.Status{"51": hu.LabelCreated, "401": hu.Exception, "40": hu.Returned, "54": hu.ReadyForPickup, "003": hu.InTransit, "?": hu.Unknown} {
		if gls.MapStatus(code) != want {
			t.Error(code)
		}
	}
}
