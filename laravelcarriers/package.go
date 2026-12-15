// Package laravelcarriers registers a shipping manager with Laravel Go.
package laravelcarriers

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	hucarriers "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/foxpost"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/gls"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/mpl"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/packeta"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type provider struct{}

// New returns a package for laravel.Options.Packages.
func New() laravel.Package { return provider{} }

// From resolves the application's manager in a handler, job or command.
func From(ctx context.Context) *hucarriers.Manager {
	return laravel.ServicesOf[*hucarriers.Manager](ctx)
}

// Register loads carrier accounts and binds the shared shipping manager to Laravel.
func (provider) Register(app *laravel.Registrar) error {
	env := app.Env()
	var cfg hucarriers.Config
	var err error
	cfg.GLS, cfg.GLSAccounts, err = read(env, "GLS", func(p string) gls.Config {
		return gls.Config{
			Username:     env.String(p+"USERNAME", ""),
			Password:     env.String(p+"PASSWORD", ""),
			ClientNumber: env.Int(p+"CLIENT_NUMBER", 0),
			Printer:      gls.Printer(env.String(p+"PRINTER", "")),
			Sandbox:      env.Bool(p+"SANDBOX", true),
			BaseURL:      env.String(p+"BASE_URL", ""),
			FeedURL:      env.String(p+"FEED_URL", ""),
		}
	})
	if err != nil {
		return err
	}
	cfg.MPL, cfg.MPLAccounts, err = read(env, "MPL", func(p string) mpl.Config {
		return mpl.Config{
			ClientID:       env.String(p+"CLIENT_ID", ""),
			ClientSecret:   env.String(p+"CLIENT_SECRET", ""),
			APIKey:         env.String(p+"API_KEY", ""),
			AccountingCode: env.String(p+"ACCOUNTING_CODE", ""),
			Agreement:      env.String(p+"AGREEMENT", ""),
			AccountNumber:  env.String(p+"ACCOUNT_NUMBER", ""),
			WebshopID:      env.String(p+"WEBSHOP_ID", ""),
			LabelType:      env.String(p+"LABEL_TYPE", ""),
			Sandbox:        env.Bool(p+"SANDBOX", true),
			BaseURL:        env.String(p+"BASE_URL", ""),
			FeedURL:        env.String(p+"FEED_URL", ""),
		}
	})
	if err != nil {
		return err
	}
	cfg.Foxpost, cfg.FoxpostAccounts, err = read(env, "FOXPOST", func(p string) foxpost.Config {
		return foxpost.Config{
			Username: env.String(p+"USERNAME", ""),
			Password: env.String(p+"PASSWORD", ""),
			APIKey:   env.String(p+"API_KEY", ""),
			Sandbox:  env.Bool(p+"SANDBOX", true),
			BaseURL:  env.String(p+"BASE_URL", ""),
			FeedURL:  env.String(p+"FEED_URL", ""),
		}
	})
	if err != nil {
		return err
	}
	cfg.Packeta, cfg.PacketaAccounts, err = read(env, "PACKETA", func(p string) packeta.Config {
		return packeta.Config{
			APIPassword: env.String(p+"API_PASSWORD", ""),
			APIKey:      env.String(p+"API_KEY", ""),
			Sender:      env.String(p+"SENDER", ""),
			BaseURL:     env.String(p+"BASE_URL", ""),
			FeedURL:     env.String(p+"FEED_URL", ""),
		}
	})
	if err != nil {
		return err
	}
	if err := env.Err(); err != nil {
		return err
	}
	app.Services(hucarriers.NewManager(cfg))
	return nil
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func read[T any](env *config.Env, carrier string, load func(string) T) (T, map[string]T, error) {
	primary := load(carrier + "_")
	named := make(map[string]T)
	for _, name := range env.List(carrier + "_ACCOUNTS") {
		_, exists := named[name]
		if !validName.MatchString(name) || exists {
			return primary, nil, fmt.Errorf("%s_ACCOUNTS: invalid or duplicate account name", carrier)
		}
		named[name] = load(carrier + "_" + strings.ToUpper(name) + "_")
	}
	return primary, named, nil
}
