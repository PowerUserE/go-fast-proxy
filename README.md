# go-fast-proxy

An HTTP/HTTPS forward proxy in Go, using only the standard library. It caches
plain HTTP responses, blocks domains, and has a small web dashboard. I wrote it
for a university networks module (CSU33032) and later cleaned it up.

## Quick start

Needs Go 1.23.4 or newer.

```sh
git clone https://github.com/PowerUserE/go-fast-proxy
cd go-fast-proxy
go run ./cmd/proxy
```

Then, in another terminal:

```sh
curl -x http://127.0.0.1:8080 http://example.com/
curl -x http://127.0.0.1:8080 https://example.com/
```

The proxy prints one line per request. Run this twice and the second line says
`HIT`, because this site allows caching for a minute:

```sh
curl -x http://127.0.0.1:8080 http://neverssl.com/
```

You can also set `127.0.0.1:8080` as the HTTP and HTTPS proxy in your browser.

| Flag      | Default          | Purpose                        |
| --------- | ---------------- | ------------------------------ |
| `-listen` | `127.0.0.1:8080` | address the proxy listens on   |
| `-admin`  | `127.0.0.1:8081` | address the dashboard uses     |

**There is no authentication.** Anyone who can reach the proxy can use it, and
anything this machine can reach, including its other local services. Only change
`-listen` or `-admin` on a network you trust.

## Dashboard

Open <http://127.0.0.1:8081/> to see cache statistics, block and unblock
domains, and watch requests live. Response times are measured until the response
headers are ready.

The same actions work from the command line:

```sh
curl -d '{"url": "example.com"}' http://127.0.0.1:8081/block
curl -d '{"url": "example.com"}' http://127.0.0.1:8081/unblock
curl http://127.0.0.1:8081/blocked
curl http://127.0.0.1:8081/metrics
curl -N http://127.0.0.1:8081/logs
```

Blocking a domain also blocks its subdomains. The dashboard must be opened by
`localhost` or an IP address, and cannot be reached through the proxy itself.

## What gets cached

The cache is shared by everyone using the proxy, so it is cautious. A response
is cached only if it is a `200` to a `GET`, the origin sent `max-age` or
`s-maxage`, and it is at most 1 MiB. Anything that could belong to one user is
never cached: requests with `Cookie` or `Authorization`, and responses that are
`private` or have `Set-Cookie` or a `Vary` other than `Accept-Encoding`. The
cache holds the 100 most recently used responses.

## Limits

- HTTPS is tunnelled, not decrypted, so it is never cached and can only be
  blocked by hostname. Most of the web is HTTPS, so expect few cache hits.
- The cache and blocklist are in memory and are lost on exit.
- Expired responses are fetched again in full, not revalidated.
- Blocking matches the name requested, not the address it resolves to, and does
  not close tunnels that are already open.
- Tunnels and transfers have no idle timeout.

## Code

- `cmd/proxy`: flags, servers and the admin API
- `internal/handler`: forwarding, tunnelling and caching rules
- `internal/cache`: LRU cache with expiry
- `internal/blocklist`: blocked domains
- `console`: dashboard, statistics and log stream

```sh
go test -race ./...
```

## Licence

[MIT](LICENSE)
