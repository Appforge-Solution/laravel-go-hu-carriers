package mpl

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strings"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/internal/wire"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// Track returns MPL scans for a tracking number, newest first.
func (c *Client) Track(ctx context.Context, number string) ([]parcel.Event, error) {
	if strings.TrimSpace(number) == "" {
		return nil, parcel.ErrInvalidRequest
	}
	data, err := c.call(ctx, "Track", http.MethodPost, "/v2/nyomkovetes/registered", map[string]any{"ids": []string{number}, "state": "all", "language": "hu"})
	if err != nil {
		return nil, err
	}
	var res struct {
		TrackAndTrace []struct {
			C1, C9, C11, C12, C13 string
			C43                   wire.Text
		}
	}
	if json.Unmarshal(data, &res) != nil || res.TrackAndTrace == nil {
		return nil, c.api.Invalid("Track")
	}
	var events []parcel.Event
	for _, row := range res.TrackAndTrace {
		at, err := wire.LocalTime("Europe/Budapest", row.C11+" "+cmp.Or(row.C12, "000000"), "20060102 150405", "20060102 15:04:05", "2006.01.02 15:04:05", "2006-01-02 15:04:05")
		if err != nil || row.C43 == "" || (row.C1 != "" && row.C1 != number) {
			return nil, c.api.Invalid("Track")
		}
		code := string(row.C43)
		events = append(events, parcel.Event{
			Code:        code,
			Status:      MapStatus(code, row.C9),
			At:          at,
			Description: row.C9,
			Location:    row.C13,
		})
	}
	return wire.NewestFirst(events), nil
}

// MapStatus refines the C43 category with the Hungarian or English C9 description.
func MapStatus(category, description string) parcel.Status {
	text := strings.ToLower(description)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(text, w) {
				return true
			}
		}
		return false
	}
	switch strings.TrimSpace(category) {
	case "1":
		if has("felvétel", "felvéve", "átvéve a feladótól", "acceptance completed", "in transit to post office") {
			return parcel.InTransit
		}
		return parcel.LabelCreated
	case "2":
		return parcel.InTransit
	case "3", "4", "5":
		if has("visszaküld", "visszakézbes", "feladónak vissza", "returned to sender") {
			return parcel.Returned
		}
		if has("sikertelen", "nem kézbesít", "unsuccessful", "cannot be delivered", "failed") {
			return parcel.Exception
		}
		switch strings.TrimSpace(category) {
		case "3":
			return parcel.InTransit
		case "4":
			if has("átvehető", "érkezett", "collection", "available", "ready for pick") {
				return parcel.ReadyForPickup
			}
			return parcel.OutForDelivery
		case "5":
			if has("utánvét", "utalt", "elszámolási", "elszamolasi", "cash on delivery paid") {
				return parcel.Unknown
			}
			return parcel.Delivered
		}
	}
	return parcel.Unknown
}

// PickupPoints combines the Magyar Posta pickup point and locker feeds.
func (c *Client) PickupPoints(ctx context.Context) ([]parcel.PickupPoint, error) {
	var points []parcel.PickupPoint
	for _, kind := range []string{"PP", "CS"} {
		data, err := c.api.Feed(ctx, strings.TrimRight(c.cfg.FeedURL, "/")+"/PostInfo_"+kind+"2.xml")
		if err != nil {
			return nil, err
		}
		var feed struct {
			Posts []struct {
				ID     string `xml:"ID"`
				Name   string `xml:"name"`
				City   string `xml:"city"`
				Zip    string `xml:"zipCode,attr"`
				Street string `xml:"street>name"`
				Kind   string `xml:"street>type"`
				Number string `xml:"street>houseNumber"`
			} `xml:"post"`
		}
		if xml.Unmarshal(data, &feed) != nil || feed.Posts == nil {
			return nil, c.api.Invalid("PickupPoints")
		}
		for _, p := range feed.Posts {
			if p.ID == "" || p.Name == "" {
				continue
			}
			line := strings.Join(strings.Fields(p.Street+" "+p.Kind+" "+p.Number), " ")
			points = append(points, parcel.PickupPoint{
				ID:       p.ID,
				Name:     p.Name,
				Street:   line,
				City:     p.City,
				Postcode: p.Zip,
				Locker:   kind == "CS",
			})
		}
	}
	return points, nil
}
