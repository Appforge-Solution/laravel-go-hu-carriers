# Hungarian parcel carriers for Go

[![CI](https://github.com/Appforge-Solution/laravel-go-hu-carriers/actions/workflows/ci.yml/badge.svg)](https://github.com/Appforge-Solution/laravel-go-hu-carriers/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Appforge-Solution/laravel-go-hu-carriers.svg)](https://pkg.go.dev/github.com/Appforge-Solution/laravel-go-hu-carriers)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](go.mod)

Create, label, track and cancel parcels with **GLS Hungary (MyGLS)**, **MPL (Magyar Posta API v2)**, **Foxpost** and **Packeta**. Fetch Hungarian pickup points through the same client. The carrier clients and manager use the Go standard library. Only `laravelcarriers` imports Laravel Go. See [llms.txt](llms.txt) for a concise AI-agent reference.

Requires Go 1.27 or newer. The Laravel integration targets `go.laravel.com v0.3.0`.

```sh
go get github.com/Appforge-Solution/laravel-go-hu-carriers
```

## Laravel Go

Import `go.laravel.com` as `laravel` and `github.com/Appforge-Solution/laravel-go-hu-carriers/laravelcarriers`. Add the package to your existing options. This example starts a minimal application and reads public GLS shops.

```go
app, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelcarriers.New()}})
if err != nil { log.Fatal(err) }
defer app.Close()
ctx := app.Context(context.Background())
if points, err := laravelcarriers.From(ctx).GLS().PickupPoints(ctx); err != nil { log.Print(err) } else { fmt.Println(len(points)) }
```

Inside a handler, job or command, use its existing context. `laravelcarriers.From(ctx)` resolves the same `*hucarriers.Manager` as `laravel.ServicesOf[*hucarriers.Manager](ctx)`.

## Standalone Go

Import `github.com/Appforge-Solution/laravel-go-hu-carriers` as `hucarriers`. No credentials are needed for this example.

```go
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
mgr := hucarriers.NewManager(hucarriers.Config{})
points, err := mgr.Foxpost().PickupPoints(ctx)
if err != nil { log.Print(err) } else { fmt.Println(len(points)) }
```

For authenticated calls, pass a carrier config such as `hucarriers.Config{GLS: gls.Config{Username: user, Password: password, ClientNumber: number, Sandbox: true}}`. Import `gls` from the module’s `/gls` subpackage. You can also use `gls.New(cfg)` directly. Reuse clients across requests.

## Ship one parcel

With a configured manager and two `hucarriers.Address` values, build a request using grams and whole HUF. Supply a stable, unique order reference.

```go
var carrier hucarriers.Carrier = mgr.GLS()
req := hucarriers.NewParcel(orderID).From(sender).To(recipient).Weighing(750).WithCOD(4500)
p, err := carrier.CreateParcel(ctx, req)
if err != nil { return err }
// Persist the account, p.ID, p.TrackingNumber and p.Label before further calls.
```

| Operation | Usage |
| --- | --- |
| Pickup delivery | Select a point from `carrier.PickupPoints(ctx)` and use `req = req.At(point)` before creation. |
| Label | Save `p.Label` immediately if present. Otherwise call `carrier.GetLabel(ctx, p.ID)`. MyGLS can refuse a second print. |
| Tracking | `carrier.Track(ctx, p.TrackingNumber)` returns newest-first events. Check the length before reading the first event. |
| Cancellation | `carrier.DeleteParcel(ctx, p.ID)` requests cancellation on the original account. |
| MPL handover | `mgr.MPL().CloseShipments(ctx)` closes the account’s open shipments. Save `manifest.PDF` and `manifest.Prices`. |

Events include the original code, description, location, time and normalized status. Statuses are `Pending`, `LabelCreated`, `InTransit`, `OutForDelivery`, `ReadyForPickup`, `Delivered`, `Returned`, `Cancelled`, `Exception` and `Unknown`. A return in progress stays `InTransit` until confirmed. Install time zone data for Budapest and Prague in minimal containers.

## Accounts and environment

Laravel reads these variables through `app.Env()`. Configure only the carriers you use. Missing credentials fail on the first operation that requires them.

| Client | Laravel settings | Notes |
| --- | --- | --- |
| `mgr.GLS()` | `GLS_USERNAME`, `GLS_PASSWORD`, `GLS_CLIENT_NUMBER`, optional `GLS_PRINTER` | Defaults to `Connect`. Also supports `A4_2x2`, `Thermo`, `ShipItThermoPdf` and `ThermoZPL`. Provide `HouseNumber` separately for complex streets. |
| `mgr.MPL()` | `MPL_CLIENT_ID`, `MPL_CLIENT_SECRET`, `MPL_ACCOUNTING_CODE`, `MPL_API_KEY` when issued | Optional `MPL_AGREEMENT`, `MPL_WEBSHOP_ID`, `MPL_LABEL_TYPE`. COD requires `MPL_ACCOUNT_NUMBER`. OAuth tokens are cached per client. |
| `mgr.Foxpost()` | `FOXPOST_USERNAME`, `FOXPOST_PASSWORD`, `FOXPOST_API_KEY` | Supply email and a Hungarian mobile. Use `WithSize("M")` to specify the actual parcel size. The weight-based default is S up to 15 kg and M above. |
| `mgr.Packeta()` | `PACKETA_API_PASSWORD`, `PACKETA_SENDER` and `PACKETA_API_KEY` for feeds | Pickup delivery only. Set `FirstName`, `LastName`, a contact method and `WithValue(huf)`. COD must be divisible by 5 HUF. |

**Endpoint defaults** — Laravel uses sandboxes for GLS, MPL and Foxpost until each carrier’s `_SANDBOX` variable is set to `false`. Standalone configs use live endpoints unless `Sandbox: true` is set. Packeta defaults to production in both modes. Use a local test server for Packeta development.

Set `GLS_ACCOUNTS=secondary` and supply `GLS_SECONDARY_USERNAME`, `GLS_SECONDARY_PASSWORD`, `GLS_SECONDARY_CLIENT_NUMBER` and the named account’s sandbox setting. Resolve with `client, err := mgr.GLSAccount("secondary")`. Use the same pattern for MPL, Foxpost and Packeta. Names are comma-separated lowercase identifiers. Standalone configs accept maps such as `GLSAccounts: map[string]gls.Config{"secondary": cfg}`. Accounts never inherit credentials.

## Failure handling and tests

Use `errors.Is` with `ErrInvalidRequest`, `ErrConfiguration`, `ErrRejected`, `ErrTransport` or `ErrInvalidResponse`. Use `errors.As` with `*hucarriers.Error` for the operation, HTTP status and carrier code when available. The library does not automatically retry writes. After a timeout, check the carrier’s records before resubmitting.

Cache pickup feeds outside the checkout path. Keep the last successful snapshot during temporary errors, including [Packeta feed regeneration](https://docs.packeta.com/docs/pudo-delivery/packeta-pudos). Overrides use `BaseURL` for the API origin and `FeedURL` for the full GLS or Foxpost feed URL, MPL feed directory or Packeta feed origin. Laravel exposes the same settings through `_BASE_URL` and `_FEED_URL`.

```sh
go test -race ./...
go vet ./...
```

Install the [integration skill](skills/laravel-go-hu-carriers/SKILL.md) with `npx skills add Appforge-Solution/laravel-go-hu-carriers --skill laravel-go-hu-carriers`.

[MIT license](LICENSE) · [Security](SECURITY.md) · [llms.txt](llms.txt)

---

<sub>Maintained by [AppForge Solution Kft.](https://appforge.hu) — custom enterprise ERP, e-commerce logistics, and production AI engineering in Budapest & the EU.</sub>

