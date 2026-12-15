// Package wire contains bounded HTTP and decoding helpers for the carrier protocols.
package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// API associates a carrier name with the HTTP client used for its requests.
type API struct {
	Name   string
	Client *http.Client
}

// New copies the supplied client, disables redirects and defaults a zero timeout to 30 seconds.
func New(name string, client *http.Client) API {
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	if c.Timeout == 0 {
		c.Timeout = 30 * time.Second
	}
	// Redirects could forward custom authentication headers or repeat a write.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return API{name, &c}
}

// Invalid reports an invalid response for the given operation.
func (a API) Invalid(op string) error {
	return &parcel.Error{Carrier: a.Name, Operation: op, Err: parcel.ErrInvalidResponse}
}

// Rejected records a carrier rejection and its API error code.
func (a API) Rejected(op, code string) error {
	return &parcel.Error{Carrier: a.Name, Operation: op, Code: code, Err: parcel.ErrRejected}
}

// Do sends a request and reads at most 64 MiB of a successful response.
func (a API) Do(ctx context.Context, op, method, endpoint string, body []byte, headers http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil || req.URL.Host == "" || (req.URL.Scheme != "https" && req.URL.Scheme != "http") || req.URL.User != nil {
		return nil, parcel.ErrConfiguration
	}
	for k, values := range headers {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	res, err := a.Client.Do(req)
	if err != nil {
		return nil, a.transport(op, err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, &parcel.Error{Carrier: a.Name, Operation: op, HTTPStatus: res.StatusCode, Err: parcel.ErrRejected}
	}
	const limit = 64 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, a.transport(op, err)
	}
	if len(data) > limit {
		return nil, a.Invalid(op)
	}
	return data, nil
}

func (a API) transport(op string, err error) error {
	// A url.Error can contain the feed key, so never wrap it verbatim.
	cause := parcel.ErrTransport
	for _, target := range []error{context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, target) {
			cause = target
		}
	}
	return &parcel.Error{Carrier: a.Name, Operation: op, Err: cause}
}

// Feed downloads a pickup point feed with a GET request.
func (a API) Feed(ctx context.Context, endpoint string) ([]byte, error) {
	return a.Do(ctx, "PickupPoints", http.MethodGet, endpoint, nil, nil)
}

// PDF returns data if it starts with the PDF signature.
func (a API) PDF(op string, data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, a.Invalid(op)
	}
	return data, nil
}

// Text accepts JSON string and numeric identifiers without losing precision.
type Text string

// UnmarshalJSON decodes a string, number or null without rounding numeric IDs.
func (t *Text) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*t = ""
		return nil
	}
	if b[0] == '"' {
		return json.Unmarshal(b, (*string)(t))
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*t = Text(n)
	return nil
}

// PositiveID parses a positive decimal identifier without a leading plus sign.
func PositiveID(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || strings.HasPrefix(s, "+") {
		return 0, parcel.ErrInvalidRequest
	}
	return n, nil
}

// NewestFirst stably sorts events in place by descending timestamp and returns the slice.
func NewestFirst(events []parcel.Event) []parcel.Event {
	slices.SortStableFunc(events, func(a, b parcel.Event) int { return b.At.Compare(a.At) })
	return events
}

// LocalTime tries the supplied layouts in order, interpreting unzoned times in zone.
func LocalTime(zone, value string, layouts ...string) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, parcel.ErrInvalidResponse
}

// Rows accepts a JSON array or a named array inside a response envelope.
func Rows[T any](data []byte, key string) ([]T, error) {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '{' {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, err
		}
		data = envelope[key]
	}
	var rows []T
	if json.Unmarshal(data, &rows) != nil || rows == nil {
		return nil, parcel.ErrInvalidResponse
	}
	return rows, nil
}
