package wire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

func TestRedirectAndTransportPrivacy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/private" {
			t.Error("redirect followed")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	api := New("test", srv.Client())
	_, err := api.Feed(t.Context(), srv.URL+"/private")
	srv.Close()
	var e *parcel.Error
	if !errors.As(err, &e) || e.HTTPStatus != 307 {
		t.Fatal(err)
	}
	_, err = api.Feed(t.Context(), srv.URL+"/private")
	if !errors.Is(err, parcel.ErrTransport) || strings.Contains(fmt.Sprint(err), "private") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := api.Feed(ctx, srv.URL); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
