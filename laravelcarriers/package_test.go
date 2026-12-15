package laravelcarriers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hucarriers "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/laravelcarriers"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

func TestPackage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var auth struct {
			Username         string
			ClientNumberList []int
		}
		if json.NewDecoder(r.Body).Decode(&auth) != nil ||
			auth.Username != "other" ||
			len(auth.ClientNumberList) != 1 ||
			auth.ClientNumberList[0] != 42 {
			t.Error("wrong account")
		}
		fmt.Fprint(w, `{"ParcelStatusList":[]}`)
	}))
	defer server.Close()
	env := config.NewEnv(map[string]string{
		"APP_ENV": "testing", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory", "LOG_CHANNEL": "stderr",
		"GLS_ACCOUNTS":                "secondary",
		"GLS_SECONDARY_USERNAME":      "other",
		"GLS_SECONDARY_PASSWORD":      "fixture",
		"GLS_SECONDARY_CLIENT_NUMBER": "42",
		"GLS_SECONDARY_BASE_URL":      server.URL,
	})
	app, err := laravel.New(laravel.Options{Env: env, Packages: []laravel.Package{laravelcarriers.New()}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ctx := app.Context(t.Context())
	mgr := laravelcarriers.From(ctx)
	if mgr == nil || mgr != laravel.ServicesOf[*hucarriers.Manager](app.Context(t.Context())) {
		t.Fatal("manager not registered as singleton")
	}
	client, err := mgr.GLSAccount("secondary")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Track(ctx, "123"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.GLSAccount("unknown"); err == nil {
		t.Fatal("missing account accepted")
	}
}

func TestInvalidAccount(t *testing.T) {
	env := config.NewEnv(map[string]string{
		"APP_ENV":          "testing",
		"FOXPOST_ACCOUNTS": "primary,primary",
		"LOG_CHANNEL":      "stderr",
	})
	_, err := laravel.New(laravel.Options{Env: env, Packages: []laravel.Package{laravelcarriers.New()}})
	if err == nil || !strings.Contains(err.Error(), "FOXPOST_ACCOUNTS") {
		t.Fatalf("expected a duplicate account error, got %v", err)
	}
}
