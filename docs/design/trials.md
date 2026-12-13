# Design: trials (v0.2.0)

Status: accepted, in progress. The proxy can run trials, but there is no admin
API to start one yet.

A trial sends a small share of one route's real traffic to different backends and
compares the results with the current ones. In v0.2.0 a person decides whether to
keep the change. In v0.3.0 the proxy will decide.

Typical use: version 2 of a service runs as `app-v2`. Give it 5% of the traffic
for an hour, look at errors and latency, then keep it or stop.

## Main decisions

1. **The same client always gets the same side.** Otherwise a user would switch
   between the old and new version on every click.
2. **A trial changes backends only, not the strategy.** Both sides share the
   backends and their connection counts, so two strategies would influence each
   other and the comparison would mean little. The strategy is also one global
   setting, so keeping it would change hosts that were never tested.
3. **A restart ends the trial.** It lives in memory, and all traffic goes back to
   the current backends. Nothing about a trial is written to the configuration
   until it is kept.

## Using it

| Request | Effect |
| --- | --- |
| `POST /api/trial` | Start a trial |
| `GET /api/trial` | The running or most recent trial with its results |
| `POST /api/trial/{id}/keep` | Make the tested backends the current ones and save |
| `POST /api/trial/{id}/stop` | Send all traffic to the current backends again |

```json
{
  "domain": "app.example.com",
  "path": "/api",
  "backend_ids": ["app-v2"],
  "share_percent": 5,
  "duration_minutes": 60
}
```

- `path` names a configured path route with its own backends. Without it, the
  trial covers requests that use the backends of the virtual host itself.
- `share_percent` is 1 to 50. `duration_minutes` defaults to 60, so a forgotten
  trial ends by itself. The longest is 7 days.
- Only one trial runs at a time. Starting a second one returns 409.
- A trial does not start if the route or a backend does not exist, if the backends
  are the same as the current ones, or if none of them is healthy.

The ID in `keep` and `stop` prevents acting on a trial that someone else has
replaced in the meantime.

## Which requests take part

The proxy hashes the trial ID and the client address. The hash decides the side,
so nothing has to be stored and no cookie is added. The trial ID makes sure that
it is not always the same clients who test changes. For IPv6, only the first 64
bits count, because devices change the rest regularly.

The address is the one `ClientIPResolver` determined. This has consequences:

- **Everyone behind one address is one client.** If the proxy runs behind another
  proxy and `TRUSTED_PROXY_CIDRS` is not set, all users look like one client, and
  either all or none of them take part. A trial therefore stops by itself if,
  after 1,000 requests, it received more than double its share.
  With few clients this can also happen by chance: about 8% of the time with 20
  equally active clients, 1% with 100.
- **Few clients mean an uneven split.** With 20 clients and a 5% share, there is a
  36% chance that nobody takes part. With 100 clients it is below 1%.

## What happens to a request in the trial

1. The route is chosen as today. If it has an active trial and the client belongs
   to it, the trial's backends replace the current ones.
2. Health filtering and load balancing work as today.
3. If no trial backend is available, the current backends serve the request.
4. If an attempt fails and may be retried, the retry goes to the current backends.

Steps 3 and 4 protect users, but must not make the trial look better than it is.
**Requests are therefore counted for the side they were assigned to, and only the
first attempt counts.** The same rule applies to the current side.

As today, only safe requests without a body are retried. Writes sent to a broken
trial backend fail. An answer such as 500 is passed on, not retried. Trial
backends handle real requests, including writes, so they need access to the same
data as the current ones.

## Results

Both sides are measured over the same time and for the same route:

| Value | Meaning |
| --- | --- |
| Requests and clients | How much the result is based on |
| Errors | 5xx answers, timeouts, failed connections, broken-off responses, no backend available |
| Status classes | 2xx to 5xx. A version that answers 404 to everything has no errors, but shows up here |
| Client gave up | Not an error, but a slow side has more of them |
| Latency p50, p95, p99 | Time until the response headers, for requests that got an answer |
| Requests per backend | Shows whether a new backend received traffic at all |

`GET /api/trial` also returns the difference in error rate with a 95% interval
(Newcombe). It gives no verdict, as the interval has limits that a person must
weigh:

- **It needs enough requests.** In a simulation with 0.1% errors normally and 1.1%
  in a 5% trial, 200 trial requests revealed the difference 71% of the time, 500
  requests 94%, and 1,000 nearly always.
- **It assumes that requests are independent, but requests of one client are
  not.** In a simulation of two equal sides where 1% of clients fail every
  request, 20 trial clients with 50 requests each raised a false alarm 18% of the
  time, instead of about 4%. This is why the number of clients is shown. v0.3.0
  has to solve it before the proxy can decide alone.

A trial also cannot show whether the new backends can carry **all** traffic. They
only received a small share, which can make them look faster than they will be.

## When a trial ends

| Reason | Can still be kept |
| --- | --- |
| `kept` | - |
| `stopped` by a person | no |
| `expired` after its duration | yes |
| `share_exceeded`, see above | no |
| `config_changed` | no |

Configuration changes are never blocked, as an operator may need them in an
emergency. A trial ends with `config_changed` when a change affects what it
compares: the backends or path routes of the host, the URL, weight or enabled state
of a backend involved, the strategy, or the timeouts. All routes of the host count,
because another route can take requests away from the tested one. Disabling the
trial backend is therefore also a quick way to end a trial. An expired trial can
only be kept while none of this has changed.

A trial cannot be kept while none of its backends is healthy, as that would take
the route down.

Results stay readable until the next trial or a restart.

## Changes in the code

- **`internal/trial` (new):** the definition, the assignment of clients, counters
  and the interval. Counters have a fixed size: latency uses a histogram with
  buckets about 10% apart, because those of `DurationHistogram` are too coarse to
  compare two sides. Distinct clients are counted up to 1,000 per side.
- **`RuntimeState`:** gets a pointer to the trial, so a request sees one consistent
  combination of configuration and trial. The definition never changes. Each side
  has a lock for its counters, and the end of the trial is atomic. Expiry is
  checked when a request or an admin call arrives, so no timer is needed.
- **`Runtime`:** starts, keeps and stops trials under `updateMu`. `applyUpdate`
  compares the trial's baseline with the new snapshot. Keeping a trial is a normal
  `applyUpdate`, so if saving fails, nothing changes and the trial goes on.
- **`config.Service`:** one new change, setting the backends of a route.
- **`ProxyHandler`:** picks the side after the route is known, and records the
  result once the response has ended. Without a trial this costs one nil check.
- **Decision log:** decisions get the trial ID and side, so `GET /api/decisions`
  shows which requests took part.
- **Admin API:** four operations through `admin.proto`, gRPC, HTTP and OpenAPI,
  using `resourceMutationFailure` and `respondAdminRPCError` like backends do.

## Work, in order

1. Let `adaptive` retry a backend that failed (v0.1.1). Until then, a failing
   backend inside a trial may get no more requests, and the trial would look fine.
2. `internal/trial` with unit tests for assignment, counting and the interval.
3. Routing and lifecycle in `Runtime` and `ProxyHandler`, with race tests for
   starting, keeping and stopping under load.
4. Admin API, OpenAPI description and user documentation.
5. An end-to-end test with Docker: a good and a broken version, kept and stopped.
   It must send different client addresses, or all load lands on one side.

v0.2.0 is done when this test passes and the benchmark shows no slowdown without a
trial.

## Not included

- Decisions by the proxy (v0.3.0).
- Trials of strategies, timeouts or rate limits.
- Several trials at once, or changing the share of a running one.
- Trials across several proxy instances.
- Prometheus metrics and a Grafana panel for trials.
