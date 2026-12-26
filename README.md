# go-fast-proxy

A small HTTP/HTTPS forward proxy written in Go, with no dependencies. It sits
between your browser and the web, and gives you a live dashboard to see and
control what passes through.

- **Forwards** HTTP requests and tunnels HTTPS
- **Caches** HTTP responses in memory, following each site's caching headers
- **Blocks** domains and their subdomains, changeable while it runs
- **Shows** live requests, cache hits and response times in the dashboard

## Run it

With Go 1.23.4 or newer:

```sh
go run github.com/PowerUserE/go-fast-proxy/cmd/proxy@latest
```

The proxy listens on `127.0.0.1:8080` and the dashboard is at
<http://127.0.0.1:8081/>. Change them with `-listen` and `-admin`.

## Try it

In another terminal:

```sh
export P=http://127.0.0.1:8080 ADMIN=http://127.0.0.1:8081

# HTTPS is tunnelled
curl -x $P https://example.com/

# This site allows caching, so the second request is a HIT in the proxy's log
curl -x $P http://neverssl.com/
curl -x $P http://neverssl.com/

# Block a domain and its subdomains: the request now gets a 403
curl -d '{"url": "example.com"}' $ADMIN/block
curl -x $P http://example.com/
curl -d '{"url": "example.com"}' $ADMIN/unblock
```

To browse through it, set `127.0.0.1:8080` as your browser's HTTP and HTTPS
proxy. The admin server also has `/blocked`, `/metrics` and `/logs` (a live
stream, so use `curl -N`).

## Good to know

- **There is no authentication.** Anyone who can reach the proxy can use it to
  reach whatever this machine can. Keep it on `127.0.0.1` unless you trust the
  network.
- HTTPS is never decrypted, so it is never cached and is blocked by hostname
  only. Most sites are HTTPS, so expect few cache hits.
- The cache is shared, so it is cautious. It stores only `200` responses to
  `GET`, up to 1 MiB, where the site sent `max-age` or `s-maxage`. It skips
  anything with cookies, `Authorization`, `private`, or a `Vary` other than
  `Accept-Encoding`.
- The cache (100 responses) and blocklist are in memory and lost on exit.
- Blocking does not close tunnels that are already open.

## Develop

```sh
git clone https://github.com/PowerUserE/go-fast-proxy
cd go-fast-proxy
go run ./cmd/proxy
go test -race ./...
```

`cmd/proxy` has the flags and admin API, `internal/handler` the forwarding,
tunnelling and caching rules, `internal/cache` the LRU cache,
`internal/blocklist` the blocked domains, and `console` the dashboard.

## Licence

[MIT](LICENSE)
