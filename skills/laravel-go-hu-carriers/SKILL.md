---
name: laravel-go-hu-carriers
description: Integrate or troubleshoot GLS Hungary, MPL, Foxpost and Packeta shipping in Go or Laravel Go using the AppForge carrier module. Use for parcel creation, labels, tracking, pickup points, account selection and MPL manifests.
---

# Hungarian shipping in Go

Use `github.com/Appforge-Solution/laravel-go-hu-carriers` as `hucarriers`. Inspect the installed version with `go doc` before changing an existing integration.

- In Laravel Go, append `laravelcarriers.New()` to `laravel.Options.Packages` once. Retrieve `laravelcarriers.From(ctx)` from an application-scoped context. Preserve existing packages and services.
- In standalone Go, reuse `hucarriers.NewManager(hucarriers.Config{...})` or one carrier's `New` client. Recreating an MPL client discards its OAuth cache.
- Load only the accounts in use. For example, `GLS_ACCOUNTS=secondary` selects the `GLS_SECONDARY_` environment prefix. Handle the error from `mgr.GLSAccount("secondary")`. Persist the account name with the parcel and reuse it for every operation.
- Build a single parcel with `hucarriers.NewParcel(ref).From(sender).To(recipient).Weighing(grams)`. Set whole HUF amounts. For pickup delivery, pass a complete point returned by the same client to `At(point)`. Keep a last-known-good local feed during temporary outages.
- For GLS supply separate street and house number if ambiguous. For MPL preserve the pickup site name and locker flag. Foxpost requires a Hungarian mobile and email. Packeta requires a point, declared value, two name parts and COD divisible by five.
- Persist `Parcel.ID`, `TrackingNumber` and any creation label immediately. Call `GetLabel` and `DeleteParcel` with the ID. Call `Track` with the tracking number. Events are newest first and may be empty. Preserve unknown carrier codes.
- Close an MPL account's open shipments with `CloseShipments(ctx)` only at the intended handover. Save the PDF and prices.

Use `httptest.NewServer` with synthetic credentials for verification. Keep Packeta requests local in tests because its default endpoint is live. Avoid logging payloads, feed URLs or labels. Reconcile ambiguous writes with the carrier before retrying. Run `go test -race ./...` and `go vet ./...` in the affected module.

