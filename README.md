# gopoint

A Go SDK for SharePoint REST and Microsoft Graph: typed services for sites, lists, items, files, pages, permissions,
search and more, on top of one shared HTTP client with authentication, retries, throttling and paging built in.

This README is the guide: concepts, configuration and usage. The per-package API reference (every type, function and
runnable example) is generated from the source on [pkg.go.dev](https://pkg.go.dev/github.com/14096/gopoint).

## Contents

- [Installation](#installation) · [Quick start](#quick-start) · [Package layout](#package-layout)
- [Authentication](#authentication) · [SharePoint REST](#sharepoint-rest) · [Microsoft Graph](#microsoft-graph)
- [Querying and paging](#querying-and-paging) · [Batching](#batching) · [Delta queries](#delta-queries)
- [Files](#files) · [Webhooks and notifications](#webhooks-and-notifications)
- [Anything not wrapped yet](#anything-not-wrapped-yet) · [Error handling](#error-handling)
- [Retries and throttling](#retries-and-throttling) · [Configuring the HTTP client](#configuring-the-http-client)
- [Logging and observability](#logging-and-observability) · [Security notes](#security-notes)
- [License](#license)

> **Status:** pre-release (`v0.0.1-beta4`). This project is not production ready.

## Installation

Requires Go 1.27 or newer.

```sh
go get github.com/14096/gopoint@v0.0.1-beta4
```

## Quick start

```go
import (
	"github.com/14096/gopoint/auth"
	"github.com/14096/gopoint/graph"
	"github.com/14096/gopoint/httpx"
	"github.com/14096/gopoint/sharepoint"
)

cred, err := auth.NewCertificateFromFile(tenantID, clientID, "app.pfx", "pw", auth.Options{})
if err != nil {
	log.Fatal(err)
}

sp, err := sharepoint.New("https://contoso.sharepoint.com/sites/team", cred, sharepoint.Options{})
if err != nil {
	log.Fatal(err)
}
lists, err := sp.Lists().All(ctx, httpx.ODataQuery{})

g, err := graph.New(cred, graph.Options{})
if err != nil {
	log.Fatal(err)
}
site, err := g.Sites().ByPath(ctx, "contoso.sharepoint.com", "/sites/team")
```

Runnable programs for every credential type are in [examples/](examples). Every method takes a `context.Context`
first; cancelling it aborts the call, including retry waits.

## Package layout

| Package          | Purpose                                                                                         |
| ---------------- | ----------------------------------------------------------------------------------------------- |
| `auth`           | Credentials (device code, interactive browser, certificate) and the `auth.Credential` interface |
| `sharepoint`     | SharePoint REST client; typed services live in subpackages (`sharepoint/lists`, ...)            |
| `sharepoint/spx` | Helpers for SharePoint paths: list references (`ByTitle`, `ByID`), quoting, request builders    |
| `graph`          | Microsoft Graph client; typed services live in subpackages (`graph/sites`, ...)                 |
| `httpx`          | Generic REST client: auth, retries, errors, paging, delta, OData query options                  |

Services only need an `httpx.Doer`, so they can be constructed directly (`lists.New(doer)`) with any client,
including your own `httpx.Client` or a test double.

## Querying and paging

`httpx.ODataQuery` carries the system query options shared by both APIs and is accepted by most listing methods:

```go
q := httpx.ODataQuery{
	Select:  []string{"Id", "Title"},
	Filter:  "Status eq " + httpx.QuoteString("Open"), // QuoteString escapes single quotes
	OrderBy: []string{"Title"},
	Top:     100,
}
```

Collections follow next links automatically (`@odata.nextLink`, `odata.nextLink` and `d.__next`) and understand both
the `value` and `d.results` envelopes. Services expose either `All` (collects everything into a slice) or `Iter`
(a Go iterator that stops fetching when you break out of the loop). The same is available for your own calls:

```go
for it, err := range httpx.Paginate[Item](ctx, g.Raw(), httpx.NewRequest("GET", "/sites/root/lists")) {
	if err != nil {
		return err
	}
	_ = it
}
all, err := httpx.Collect[Item](ctx, g.Raw(), httpx.NewRequest("GET", "/sites/root/lists"))
```

If a server returns the same next link twice, paging stops with `httpx.ErrPaginationLoop` instead of looping forever.

`sharepoint/spx` helps with SharePoint specifics: `spx.ByTitle("Tasks")` / `spx.ByID(guid)` reference a list,
`spx.Quote` / `spx.QuotePath` escape literals and paths, and `spx.Get/Post/Merge/Remove` build requests for `Raw()`.

## Authentication

Credentials implement `auth.Credential` and work with both `graph.Client` and `sharepoint.Client`;
each client asks for `<resource>/.default`, so one credential serves both services.

| Credential                                  | Kind      | Use when                    | Entra app registration                                                                                                        |
| ------------------------------------------- | --------- | --------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `NewDeviceCode`                             | delegated | headless / SSH / no browser | public client, "Allow public client flows" = yes                                                                              |
| `NewInteractiveBrowser`                     | delegated | desktop tools               | public client, redirect URI `http://localhost` (mobile & desktop platform)                                                    |
| `NewCertificate` / `NewCertificateFromFile` | app-only  | services, automation        | upload the public cert; grant **application** permissions (e.g. `Sites.Selected`, `Sites.FullControl.All`) with admin consent |

```go
// Delegated, headless
cred, err := auth.NewDeviceCode(auth.DeviceCodeConfig{
	TenantID: tenantID, // tenant ID/domain, or "organizations"
	ClientID: clientID,
	Prompt:   func(m auth.DeviceCodeMessage) error { fmt.Println(m.Message); return nil }, // default: stderr
})

// Delegated, desktop
cred, err = auth.NewInteractiveBrowser(auth.BrowserConfig{TenantID: tenantID, ClientID: clientID}) // PKCE, loopback redirect

// App-only (PEM or PFX; or auth.NewCertificate with CertificateConfig for in-memory bytes)
cred, err = auth.NewCertificateFromFile(tenantID, clientID, "app.pfx", "pw", auth.Options{})
```

All credentials embed `auth.Options` (`Authority`, `HTTPClient`), are safe for concurrent use, and cache tokens per scope
until shortly before they expire. Delegated credentials sign in on first use and refresh silently afterwards.

- SharePoint app-only access requires a **certificate**; client secrets are rejected by SharePoint.
- Certificates may be PEM (cert + unencrypted RSA key) or PFX. Only RSA keys are supported.
- Delegated credentials keep the refresh token in memory only; nothing is written to disk.
- Use `auth.Options{Authority: ...}` for sovereign clouds.
- Any other token source can be plugged in by implementing `auth.Credential` (for example an adapter around `azidentity`).

## SharePoint REST

```go
sp, _ := sharepoint.New("https://contoso.sharepoint.com/sites/team", cred, sharepoint.Options{})
items, _ := sp.Items().All(ctx, spx.ByTitle("Projects"), httpx.ODataQuery{Filter: "Status eq 'Open'"})
```

| Accessor         | Package                   | Operations                                                                                       |
| ---------------- | ------------------------- | ------------------------------------------------------------------------------------------------ |
| `Web()`          | `sharepoint/web`          | get, subwebs, create subweb                                                                      |
| `Lists()`        | `sharepoint/lists`        | get, all, create, update, delete                                                                 |
| `Fields()`       | `sharepoint/fields`       | list, get, create, update, delete (web or list)                                                  |
| `ContentTypes()` | `sharepoint/contenttypes` | list, get, create, delete (web or list)                                                          |
| `Items()`        | `sharepoint/items`        | get, query (OData, paged), create, update, delete                                                |
| `Files()`        | `sharepoint/files`        | list files/folders, create folder, upload, chunked upload (large files), download, delete        |
| `Pages()`        | `sharepoint/pages`        | modern site pages: list, get, create, update (draft), publish, delete                            |
| `Folders()`      | `sharepoint/folders`      | get, exists, children, create, rename, move, delete, recycle                                     |
| `Navigation()`   | `sharepoint/navigation`   | quick launch / top bar nodes: list, get, add, add child, update, delete                          |
| `Permissions()`  | `sharepoint/permissions`  | role assignments, grant/revoke, break/reset inheritance, effective permissions, role definitions |
| `RecycleBin()`   | `sharepoint/recyclebin`   | web / site bins: list, get, restore, delete, second stage, restore all, empty                    |
| `Users()`        | `sharepoint/users`        | site users, ensure user, site groups, group membership                                           |
| `Search()`       | `sharepoint/search`       | query (paged iterator), suggest                                                                  |
| `Sharing()`      | `sharepoint/sharing`      | create/delete sharing links, invite people                                                       |
| `Views()`        | `sharepoint/views`        | list views: all, get, by title, create, update, delete, view fields (add, remove, move, set)     |
| `HubSites()`     | `sharepoint/hubsites`     | list, get, current, register, unregister, update, join, leave                                    |
| `Webhooks()`     | `sharepoint/webhooks`     | list webhooks: list, add, renew, delete, plus an `http.Handler` for notifications                |

## Microsoft Graph

Graph v1.0 by default; set `graph.Options.BaseURL` for `beta` or national clouds.

```go
g, _ := graph.New(cred, graph.Options{})
site, _ := g.Sites().ByPath(ctx, "contoso.sharepoint.com", "/sites/team")
for it, err := range g.Items().Iter(ctx, site.ID, "Projects", httpx.ODataQuery{Top: 100}) {
	if err != nil {
		return err
	}
	fmt.Println(it.ID)
}
```

| Accessor          | Package               | Operations                                                          |
| ----------------- | --------------------- | ------------------------------------------------------------------- |
| `Sites()`         | `graph/sites`         | root, get, by path, search, subsites                                |
| `Lists()`         | `graph/lists`         | iter, all, get, create, delete                                      |
| `Columns()`       | `graph/columns`       | list (site or list), create, delete                                 |
| `Items()`         | `graph/items`         | iter, all, get, create, update, delete (fields expanded by default) |
| `ContentTypes()`  | `graph/contenttypes`  | list (site or list), get                                            |
| `Pages()`         | `graph/pages`         | site pages: iter, get, create, update, publish, delete              |
| `Folders()`       | `graph/folders`       | get, children, create, rename, move, copy, delete, permanent delete |
| `Permissions()`   | `graph/permissions`   | item permissions (list, get, update, delete), site app permissions  |
| `RecycleBin()`    | `graph/recyclebin`    | iter, restore, delete (**beta endpoint only**)                      |
| `Users()`         | `graph/users`         | me, users, groups, membership                                       |
| `Search()`        | `graph/search`        | Microsoft Search query (paged iterator)                             |
| `Sharing()`       | `graph/sharing`       | create link, invite, unshare, resolve sharing URL                   |
| `Drives()`        | `graph/drives`        | drives, children, download, upload (resumable), delete, delta       |
| `Subscriptions()` | `graph/subscriptions` | change notifications: create, get, iter, renew, delete, `Handler`   |
| `TermStore()`     | `graph/termstore`     | managed metadata: groups, sets, terms, create/delete term           |

## Batching

Both clients send many calls in one round trip, in input order. A failing sub-request does not fail the call; check `Err()` on each result.

```go
res, err := g.Batch(ctx, []graph.BatchRequest{{URL: "/sites/root"}, {URL: "/me"}}) // 20 per call
res, err = sp.Batch(ctx, []sharepoint.BatchRequest{{Path: "web?$select=Title"}})  // 100 per call
var web struct{ Title string }
err = res[0].JSON(&web)
```

## Delta queries

```go
changed, link, err := g.Drives().Delta(ctx, driveID, "") // empty link: full enumeration
// store link, later:
changed, link, err = g.Drives().Delta(ctx, driveID, link) // only changes; Item.Deleted marks removals
```

`g.Items().Delta(ctx, site, list, link)` does the same for list items.

## Files

- `sp.Files().Download(ctx, fileURL)` and `g.Drives().Download(ctx, driveID, itemID)` return the whole file as `[]byte`.
- `sp.Files().UploadLarge(ctx, folderURL, name, readerAt, size, overwrite, progress)` uses SharePoint's chunked upload and keeps one chunk in memory.
- `g.Drives().Upload` switches to a resumable upload session above 4 MB.

To stream a large download instead of buffering it, use `DoStream` on the raw client. The body is returned unread and
you must close it; retries and error mapping apply until a 2xx response arrives:

```go
resp, err := g.Raw().DoStream(ctx, httpx.NewRequest("GET", "/drives/"+driveID+"/items/"+itemID+"/content"))
if err != nil {
	return err
}
defer resp.Stream.Close()
_, err = io.Copy(dst, resp.Stream)
```

`DoStream` bypasses middleware and `MaxResponseBytes`. Pre-authenticated URLs (for example upload sessions or
download URLs) can be requested with `httpx.WithNoAuth()`.

## Webhooks and notifications

```go
http.Handle("/hook", subscriptions.Handler("my-state", func(n subscriptions.Notification) { /* ... */ })) // Graph
http.Handle("/sp-hook", webhooks.Handler("my-state", func(n webhooks.Notification) { /* ... */ }))        // SharePoint
```

The handlers answer the validation handshake and drop notifications with a different `clientState`.
Subscriptions expire: renew them with `Renew` (Graph and SharePoint webhooks).

## Error handling

Non-2xx responses are returned as `*httpx.Error`, parsed from Graph, SharePoint verbose and SharePoint nometadata bodies:

```go
var e *httpx.Error
if errors.As(err, &e) {
	fmt.Println(e.Status, e.Code, e.Message, e.RequestID, e.RetryAfter) // e.Raw holds the body (max 64 KB)
}
```

Helpers test the common cases and work through wrapped errors:

| Helper                            | Status                              |
| --------------------------------- | ----------------------------------- |
| `httpx.IsUnauthorized(err)`       | 401                                 |
| `httpx.IsForbidden(err)`          | 403                                 |
| `httpx.IsNotFound(err)`           | 404                                 |
| `httpx.IsConflict(err)`           | 409                                 |
| `httpx.IsPreconditionFailed(err)` | 412 (e.g. `If-Match` ETag mismatch) |
| `httpx.IsThrottled(err)`          | 429                                 |

`httpx.StatusOf(err)` returns the status, or 0 if `err` is not an `*httpx.Error`. Other errors you may see:
`*auth.OAuthError` (identity platform failures), `httpx.ErrResponseTooLarge` and `httpx.ErrPaginationLoop`.
Optimistic concurrency uses ETags: read `resp.ETag()` from `Send` and pass `httpx.WithIfMatch(etag)`.

## Retries and throttling

- 429 and 503 are retried for every method. 504 and transient network errors (timeouts, connection reset, EOF) are retried for idempotent methods only (GET, HEAD, PUT, DELETE, OPTIONS).
- The server's `Retry-After` is honoured, otherwise exponential backoff with jitter is used.
- A `Retry-After` longer than `MaxRetryAfter` (default 2 minutes) is not waited for: the call fails with the original `*httpx.Error`, and `Error.RetryAfter` tells you how long the server asked for so you can reschedule.
- `MaxAttempts` is the total number of tries (default 4); `sharepoint.Options` and `graph.Options` expose it.
- Set a decorated user agent, which SharePoint Online treats better when throttling: `sharepoint.Options{UserAgent: httpx.ISVUserAgent("Acme", "SyncTool", "1.0")}`.
- `resp.RateLimit()` exposes the `RateLimit-Limit`, `-Remaining` and `-Reset` headers (reset may be seconds or an HTTP date), so you can slow down before being throttled.

## Anything not wrapped yet

Both clients expose `Raw()`, the generic client (auth, retry, error mapping and paging included):

```go
var out map[string]any
err := g.Raw().Get(ctx, "/sites/root/permissions", &out)
err = sp.Raw().Post(ctx, "web/ensureuser", map[string]string{"logonName": "i:0#.f|membership|a@b.c"}, &out)
```

Per-call options work on every `Raw()` helper, and generic helpers return typed results:

```go
site, err := httpx.Get[Site](ctx, g.Raw(), "/sites/root")
var item Item
resp, err := sp.Raw().Send(ctx, "GET", "web/lists/getbytitle('Tasks')/items(1)", nil, &item)
err = sp.Raw().Post(ctx, "web/lists/getbytitle('Tasks')/items(1)", fields, nil,
	httpx.WithHeader("X-HTTP-Method", "MERGE"), httpx.WithIfMatch(resp.ETag()))
```

Other escape hatches: `Raw().DoHTTP(ctx, *http.Request)` for standard-library requests, `Raw().DoStream` for streaming
bodies, and `httpx.Config` for middleware and retry hooks (see [Configuring the HTTP client](#configuring-the-http-client)).

## Configuring the HTTP client

`sharepoint.Options` and `graph.Options` expose `HTTPClient`, `Logger`, `UserAgent` and `MaxAttempts` (Graph also `BaseURL`).
For everything else, build an `httpx.Client` and pass it to services directly:

```go
raw, err := httpx.New(httpx.Config{
	BaseURL: "https://graph.microsoft.com/v1.0",
	Token: func(ctx context.Context) (string, error) {
		t, err := cred.Token(ctx, auth.TokenOptions{Scopes: []string{"https://graph.microsoft.com/.default"}})
		return t.Token, err
	},
	MaxAttempts:      6,
	MinBackoff:       time.Second,
	MaxBackoff:       time.Minute,
	MaxRetryAfter:    5 * time.Minute,
	MaxResponseBytes: 64 << 20, // fail buffered responses above 64 MiB; 0 = unlimited
})
svc := sites.New(raw)
```

| `httpx.Config` field                                       | Meaning                                                                                                                     |
| ---------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `BaseURL`                                                  | Prepended to relative request paths                                                                                         |
| `HTTPClient`                                               | Defaults to a client with dial, TLS and response-header timeouts and **no** overall timeout; use the context to bound calls |
| `Token`                                                    | Returns a bearer token; nil disables authentication                                                                         |
| `Prepare`                                                  | Runs on every outgoing request (SharePoint uses it for the request digest)                                                  |
| `Header`, `UserAgent`                                      | Default headers (copied) and user agent (default `gopoint`)                                                                 |
| `MaxAttempts`, `MinBackoff`, `MaxBackoff`, `MaxRetryAfter` | Retry tuning, see above                                                                                                     |
| `MaxResponseBytes`                                         | Cap for buffered bodies (`ErrResponseTooLarge`)                                                                             |
| `ShouldRetry`                                              | Overrides the retry decision; receives the default decision. `MaxAttempts` still applies                                    |
| `OnRetry`                                                  | Called before every retry sleep: `(req, attempt, wait, err)`                                                                |
| `Middleware`                                               | Wraps `Do`, outermost first; sees the whole call, retries included                                                          |
| `Logger`                                                   | `*slog.Logger`; retries are logged at debug level                                                                           |

Per-call options (`WithHeader`, `WithQuery`, `WithOData`, `WithIfMatch`, `WithIfNoneMatch`, `WithNoAuth`) are accepted by
the `Client` helpers and by `Request.Apply`. Typed helpers `httpx.Get/Post/Put/Patch[T]`, `httpx.Call[T]` and
`httpx.Delete` work with any `Doer`.

## Logging and observability

Pass `Options.Logger` (a `*slog.Logger`) to see retries. For metrics or tracing, use `Config.Middleware` to observe whole calls
and `Config.OnRetry` to observe each retry; use a custom `HTTPClient.Transport` for per-attempt hooks.

```go
raw, _ := httpx.New(httpx.Config{
	BaseURL: base,
	Middleware: []httpx.Middleware{func(next httpx.DoFunc) httpx.DoFunc {
		return func(ctx context.Context, r *httpx.Request) (*httpx.Response, error) {
			start := time.Now()
			resp, err := next(ctx, r)
			log.Printf("%s %s took %s", r.Method, r.Path, time.Since(start))
			return resp, err
		}
	}},
	OnRetry: func(r *httpx.Request, attempt int, wait time.Duration, err error) {
		log.Printf("retry %d of %s in %s: %v", attempt, r.Path, wait, err)
	},
})
```

## Security notes

- Bearer tokens are only sent to the client's own origin: an absolute URL must have the same scheme and host (default ports are normalised) as `BaseURL`, otherwise the call fails. A same-host `http://` downgrade is refused. Use `WithNoAuth()` for pre-authenticated URLs on other hosts.
- Delegated credentials keep refresh tokens in memory only. Certificates and keys are read from the files or bytes you provide.
- `Error.Raw` can contain server-provided text; treat it as untrusted when logging it.
