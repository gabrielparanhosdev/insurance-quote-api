# Insurance Quote API

A REST API in Go that receives insurance quotes, validates them against a product catalog, stores them and tells the policy service about them through RabbitMQ. When the policy service issues a policy, the API receives a `policy.issued` message and attaches the policy id to the quote.

```
client ──HTTP──▶ API ──HTTP──▶ Catalog (WireMock, cached in memory and Redis)
                  │
                  ├──SQL──▶ PostgreSQL (quotes + outbox)
                  │
                  ├──publishes quote.received──▶ RabbitMQ ──▶ policy service
                  └◀──consumes policy.issued──── RabbitMQ ◀──┘
```

## Running

You need Docker with Compose v2. Go 1.26 is only needed to run the tests.

```sh
docker compose up -d --build
```

Compose builds the API, starts PostgreSQL, RabbitMQ, Redis, the catalog mock and Jaeger, runs the database migrations and starts the API once its dependencies are healthy. The API is ready when `/ready` answers 200:

```sh
curl localhost:8080/ready
```

```json
{"status":"ready","checks":{"consumer":"up","database":"up"}}
```

Compose works without a `.env` file, using the defaults below. To change the API port or the local credentials, copy [`.env.example`](.env.example) to `.env` and edit it. Compose reads `.env` on its own, and Git ignores it:

```sh
cp .env.example .env
```

If port 8080 is taken on your machine, set `API_PORT=8090` in `.env`, or pass it for a single run:

```sh
API_PORT=8090 docker compose up -d --build
```

Every port is bound to `127.0.0.1` only. The credentials below are the defaults.

| Service | Address | Credentials |
| --- | --- | --- |
| API | http://localhost:8080 | |
| Swagger UI | http://localhost:8080/docs/ | |
| Catalog mock | http://localhost:8081 | |
| RabbitMQ management | http://localhost:15672 | `quotes` / `quotes` |
| Jaeger UI | http://localhost:16686 | |
| PostgreSQL | localhost:5432, database `quotes` | `quotes` / `quotes` |
| Redis | localhost:6379 | |

To stop everything, run `docker compose down`. Add `-v` to also delete the database and the broker data.

## Using the API

Every request below, plus the RabbitMQ ones to issue a policy and read the queues, is in [`quotes.http`](quotes.http). It runs in the IntelliJ IDEA and GoLand HTTP Client, and in VS Code with the REST Client extension. Change `@quoteId` at the top to the id of the quote you created.

### Create a quote

The example request from the challenge is in [`cmd/api/testdata/quote_request.json`](cmd/api/testdata/quote_request.json):

```sh
curl -i localhost:8080/quotes \
  -H 'Content-Type: application/json' \
  --data-binary @cmd/api/testdata/quote_request.json
```

```
HTTP/1.1 201 Created
Location: /quotes/1
```

The response body is the stored quote, with its numeric `id` and `insurance_policy_id` still `null`.

A quote that breaks the catalog rules gets `422` with every problem at once, in the [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem format:

```json
{
  "type": "about:blank",
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "quote breaks one or more catalog rules",
  "violations": [
    {"field": "total_monthly_premium_amount", "message": "premium below minimum", "value": "49.99"}
  ]
}
```

Malformed JSON and missing fields get `400`, and a body that is not JSON gets `415`.

### Get a quote

```sh
curl localhost:8080/quotes/1
```

Returns `200` with the quote, or `404` when the id does not exist.

### Catalog scenarios

The catalog mock serves the product and offer from the challenge, plus a few that break one rule each:

| Product | Offer | Result |
| --- | --- | --- |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `adc56d77-348c-4bf0-908f-22d402ee715c` | Valid, the example from the challenge |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `bdc56d77-348c-4bf0-908f-22d402ee715c` | `422`, inactive offer |
| `2f3e8a1b-6c4d-4e5f-9a7b-1c2d3e4f5a6b` | `edc56d77-348c-4bf0-908f-22d402ee715c` | `422`, inactive product |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `cdc56d77-348c-4bf0-908f-22d402ee715c` | `422`, the product lists the offer but the catalog does not have it |
| any other id | | `422`, product or offer not found |

## Simulating the policy service

After a quote is created, a `quote.received` message lands in the `quote.received` queue. The policy service is not part of this project, so you play its role in the RabbitMQ UI.

1. Open http://localhost:15672 and sign in with `quotes` / `quotes`.
2. Under **Queues and Streams**, open `quote.received` and use **Get messages** to see the quote that was sent.
3. Under **Exchanges**, open `insurance.events` and, in **Publish message**, fill in:
   - **Routing key**: `policy.issued`
   - **Properties**: `content_type` = `application/json`
   - **Payload**, with the `quote_id` of the quote you created:

     ```json
     {"policy_id": 756969, "quote_id": 1, "issued_at": "2026-12-08T10:00:00Z"}
     ```

4. Get the quote again. It now has `"insurance_policy_id": 756969`.

The same message can be published from the terminal through the management API:

```sh
curl -u quotes:quotes localhost:15672/api/exchanges/%2F/insurance.events/publish \
  -H 'Content-Type: application/json' \
  -d '{"routing_key":"policy.issued","properties":{"content_type":"application/json"},"payload":"{\"policy_id\":756969,\"quote_id\":1,\"issued_at\":\"2026-12-08T10:00:00Z\"}","payload_encoding":"string"}'
```

A message that cannot be applied goes to the `policy.issued.dlq` queue instead of blocking the consumer: invalid JSON, a missing field, a quote that does not exist, or a quote that already has a different policy. Publishing the same policy twice changes nothing.

## Running the tests

```sh
go test ./...
```

The integration and end to end tests start real PostgreSQL, RabbitMQ, Redis and WireMock containers with [Testcontainers](https://golang.testcontainers.org/), so Docker must be running. To run only the unit tests:

```sh
go test -short ./...
```

To see the coverage:

```sh
go test ./... -coverprofile=cover.out
go tool cover -func=cover.out
```

## Architecture

The code follows Clean Architecture, also known as Ports and Adapters. Dependencies only point inward: the domain knows nothing about the application, and the application knows nothing about HTTP, PostgreSQL or RabbitMQ.

```
cmd/api/              composition root: reads the config and wires everything
internal/
  domain/             Quote, Money and the catalog rules, with no external dependency
  application/        use cases (CreateQuote, GetQuote, AttachPolicy, OutboxRelay) and the ports they need
  adapter/
    httpapi/          handlers, DTOs, middlewares and the OpenAPI docs
    catalog/          catalog HTTP client and its two cache layers
    postgres/         quote repository and outbox
    rabbitmq/         publisher, consumer and topology
  config/             environment variables, validated at startup
  observability/      logger, metrics and tracing setup
  testsupport/        helpers shared by the tests
migrations/           SQL migrations, run by golang-migrate
mocks/catalog/        WireMock mappings for the catalog
api/                  OpenAPI contract and Swagger UI
```

The ports live in [`internal/application/ports.go`](internal/application/ports.go), next to the code that uses them, as is idiomatic in Go: `Catalog`, `QuoteRepository`, `Outbox`, `EventPublisher` and `PolicyAttacher`. Swapping PostgreSQL or RabbitMQ means writing a new adapter. The use cases do not change, and they are tested with in-memory fakes.

### Creating a quote

1. The handler decodes the JSON and checks the required fields. Problems here are a `400`.
2. `CreateQuote` fetches the product and the offer through the `Catalog` port.
3. `domain.ValidateQuote` runs every rule and collects every violation. Any violation is a `422`.
4. The repository stores the quote and its `quote.received` event in a single SQL statement.
5. The API answers `201` with the quote.
6. In the background, the outbox relay publishes the event to RabbitMQ.

### Attaching a policy

1. The consumer receives `policy.issued` and decodes it.
2. `AttachPolicy` stores the policy id on the quote with a single atomic `UPDATE`.
3. Only then is the message acknowledged.

## Design decisions

### Standard library HTTP

The router is the `net/http` `ServeMux`, which understands methods and path parameters since Go 1.22 (`GET /quotes/{id}`). The API has a handful of routes, and a framework would only add a dependency that stays inside the HTTP adapter anyway.

### Money in cents

`domain.Money` is an `int64` number of cents. JSON amounts arrive as floats and are rounded to the nearest cent once, at the edge. Floats cannot be summed exactly (`0.1 + 0.2 != 0.3`), and one of the rules compares the sum of the coverages with the declared total.

### Rules as specifications

Each catalog rule is a type that implements `domain.QuoteRule`, and [`DefaultQuoteRules()`](internal/domain/rules.go) lists them:

| Rule | Checks |
| --- | --- |
| `ActiveCatalogRule` | the product and the offer are active |
| `OfferBelongsToProductRule` | the offer points to the product and the product lists the offer |
| `CoverageAmountRule` | there is at least one coverage and every amount is positive |
| `CoveragesRule` | every coverage is offered and does not exceed its maximum |
| `AssistancesRule` | every assistance is offered |
| `PremiumRangeRule` | the monthly premium is between the offer's minimum and maximum |
| `CoverageTotalRule` | the sum of the coverages equals `total_coverage_amount` |

A new rule is a new type added to the list, without touching the others. All rules run every time, so the client gets every problem in one `422` and can fix them in a single attempt. Each violation carries the field, the message and the rejected value.

### Errors in RFC 9457

Every error is `application/problem+json`. A `500` only says which operation failed, like `unexpected error while creating the quote`. The real cause goes only to the log, so nothing internal leaks to the client.

### Catalog cache in two layers

Each layer is a decorator that implements the same `Catalog` port, stacked in `main.go`:

1. **In memory, 30 seconds**, per instance. Concurrent lookups of the same id share one call with `singleflight`.
2. **Redis, 5 minutes**, shared by every instance, so a fleet of pods calls the catalog once instead of once per pod.
3. **The catalog itself**, over HTTP with a 2 second timeout.

Only successful answers are cached, so a "not found" is always checked again. If Redis is down or returns a corrupt entry, the API logs a warning and asks the catalog. The cache is an optimization, never a reason to fail a quote. Redis stores the catalog's own JSON under a versioned key (`catalog:v2:product:{id}`), so two deploys with different domain structs can share it.

### PostgreSQL schema

The `quotes` table uses `BIGINT GENERATED ALWAYS AS IDENTITY` for the numeric id, `BIGINT` cents for the amounts, `JSONB` for the coverages and the customer, and `TEXT[]` for the assistances. Migrations run in their own container before the API starts, like a Kubernetes job before a deploy, so the API never changes the schema.

### Transactional outbox

Saving the quote and publishing to RabbitMQ cannot be one transaction. If the publish ran in the request, a broker outage would leave a stored quote with no event, or answer `500` for a quote that was saved.

Instead, the quote and a `quote.received` row in the `outbox` table are inserted by one SQL statement with two CTEs, so either both exist or neither does. The event id comes from PostgreSQL's native `uuidv7()`, which is ordered by time.

A relay runs inside the API. Every second, it takes up to 100 events with `FOR UPDATE SKIP LOCKED`, publishes them one by one, waits for the broker's confirmation and deletes each one. On the first error it stops and tries again on the next tick. Several instances can run the relay without taking the same event, and a quote is created even with the broker down: the event waits in the database.

### Publishing quote.received

The event goes to the topic exchange `insurance.events` with the routing key `quote.received`, and lands in the quorum queue of the same name.

| Property | Value |
| --- | --- |
| `content_type` | `application/json` |
| `delivery_mode` | `2` (persistent) |
| `message_id` | the outbox event id, the same on every retry |
| `type` | `quote.received` |
| `timestamp` | when the event was written to the outbox, together with the quote |
| `traceparent` header | the W3C trace context of the request that created the quote |

The body is the quote, in the same format as `GET /quotes/{id}`. See [`quote_received.json`](internal/adapter/rabbitmq/testdata/quote_received.json).

The channel runs in confirm mode, so a message only counts as sent once the broker confirms it. Delivery is at least once: if the API stops between the confirmation and the delete, the event is published again with the same `message_id`, which consumers use to drop duplicates.

### Consuming policy.issued

| Name | Kind | Purpose |
| --- | --- | --- |
| `policy.issued` | quorum queue, bound to `insurance.events` | messages from the policy service |
| `insurance.events.dlx` | direct exchange | receives what the queue dead letters |
| `policy.issued.dlq` | quorum queue | messages that could not be applied |

Every failure is either permanent or transient:

- **Permanent**: invalid JSON, a missing field, a quote that does not exist or a quote that already has a different policy. The message is rejected without requeue and goes straight to the DLQ.
- **Transient**, like the database being down: the message goes back to the queue. `x-delivery-limit` is 5, so after the sixth attempt it goes to the DLQ too, instead of looping forever.

Dead lettering uses the `at-least-once` strategy with `reject-publish` overflow, so the broker does not lose a message on its way to the DLQ.

The `UPDATE` keeps the first policy with `coalesce`: the same policy again changes nothing, not even `updated_at`, and a different one returns `ErrPolicyAlreadyAttached`. Reading and then writing would leave a window between two instances, and a single statement does not.

The consumer has its own connection with a prefetch of 10. If it loses the connection, it retries after 1, 2, 4 and up to 30 seconds. On `SIGTERM`, the message in progress finishes and is acknowledged, and the ones still in the prefetch buffer go back to the queue.

### Configuration

Everything comes from environment variables, validated by `config.Load()` at startup. A wrong value stops the API before it serves a request, with every problem in one message.

| Variable | Default |
| --- | --- |
| `PORT` | `8080` |
| `DATABASE_URL` | required |
| `RABBITMQ_URL` | required |
| `RABBITMQ_TIMEOUT` | `5s` |
| `CATALOG_URL` | `http://localhost:8081` |
| `CATALOG_TIMEOUT` | `2s` |
| `CATALOG_LOCAL_CACHE_TTL` | `30s` |
| `CATALOG_REDIS_CACHE_TTL` | `5m` |
| `REDIS_ADDR` | `localhost:6379` |
| `REDIS_TIMEOUT` | `500ms` |
| `OUTBOX_POLL_INTERVAL` | `1s` |
| `OUTBOX_BATCH_SIZE` | `100` |
| `API_DOCS_DIR` | `api` |

### Security

The API was reviewed against the OWASP API Security Top 10:

- Server timeouts for headers, reads, writes and idle connections, and a 1 MiB limit on the request body.
- `Cache-Control: no-store`, `Content-Security-Policy: frame-ancestors 'none'` and `X-Content-Type-Options: nosniff` on every response.
- `415` for a body that is not JSON.
- The Swagger UI loads its assets with Subresource Integrity hashes.
- Secrets only come from the environment, and every Compose port is bound to `127.0.0.1`.
- The image is distroless, with no shell or package manager, and runs as a non-root user.

### Tests

The code was written test first. The domain and the use cases are tested without a database, a broker or HTTP, and the adapters against real PostgreSQL and RabbitMQ containers. A contract test checks the real handler responses against [`api/openapi.yaml`](api/openapi.yaml), so the docs cannot drift from the code.

The end to end test calls the same `run(ctx)` as `main`, against PostgreSQL, RabbitMQ, Redis and WireMock. It follows a quote from the `POST` to the issued policy, and stops the API in the middle of attaching a policy. Every production package under `internal/` has 100% coverage. `domaintest` and `testsupport` are test helpers, and `cmd/api` is at 88.6% because `main()` only runs as the real process. The tests were also checked with hand-made mutation testing: break the code on purpose and expect a test to fail.

## Observability

### Logs

Logs are JSON lines on stdout, written with `log/slog`, with the fields of the syslog standard ([RFC 5424](https://www.rfc-editor.org/rfc/rfc5424)):

```json
{"timestamp":"2026-12-08T20:12:15.504157Z","level":"informational","msg":"request completed","hostname":"f341320d41d3","app_name":"insurance-quote-api","procid":"1","msgid":"http.request","method":"POST","route":"/quotes","path":"/quotes","status":201,"duration_ms":62.774,"severity":6,"request_id":"RVX2HUX3GJGUYZ6AKV3QWU3ZUI","trace_id":"d68bb2d9a8111ef3f3ed212d236a3bd5","span_id":"68ad5bcec3a4b9d8"}
```

- `level` and `severity` use the 8 syslog severities, from `emergency` (0) to `debug` (7).
- `msgid` identifies the event and never changes, even if the message text does. Alerts and searches should use it.
- `request_id` is on every line written during a request, and `trace_id` and `span_id` on every line written inside a span.

| `msgid` | Level | When |
| --- | --- | --- |
| `server.listening` | notice | the API started |
| `server.shutting_down` | notice | the API received `SIGTERM` |
| `server.failed` | critical | the API could not start or stopped with an error |
| `http.request` | informational | a request finished, with method, route, status and duration |
| `quote.create_failed`, `quote.get_failed` | error | a request answered `500` |
| `readiness.check_failed` | warning | a `/ready` check is down |
| `catalog.cache.read_failed`, `catalog.cache.write_failed`, `catalog.cache.invalid_entry`, `catalog.cache.encode_failed` | warning | Redis failed and the API went to the catalog |
| `outbox.relay_failed` | error | the relay could not publish |
| `policy.attached` | informational | a policy was stored on its quote |
| `policy.dead_lettered` | warning | a `policy.issued` message went to the DLQ |
| `policy.requeued` | error | a `policy.issued` message went back to the queue |
| `policy.consumer.disconnected` | error | the consumer lost RabbitMQ and will retry |
| `tracing.failed`, `tracing.flush_failed` | warning | spans could not be exported |

The `http.request` lines of `/health`, `/ready` and `/metrics` are written at `debug`, which is below the default level. Probes and scrapes run every few seconds and would bury the real traffic.

### Request id

Every response has an `X-Request-ID` header. A caller's id is kept when it has 1 to 64 letters, digits, `.`, `_` or `-`. Otherwise the API generates one, so a malicious header cannot forge or break log lines. Send your own id to find your request in the logs:

```sh
curl -i localhost:8080/quotes/1 -H 'X-Request-ID: my-request-1'
docker compose logs api | grep my-request-1
```

### Health and readiness

| Route | Kind | Answers |
| --- | --- | --- |
| `/health` | liveness | `200` while the process is running |
| `/ready` | readiness | `200` when every check is up, `503` otherwise, with each check as `up` or `down` |

`/ready` has two checks:

- `database` pings PostgreSQL on every call, with a 2 second timeout.
- `consumer` turns `up` after the first time the `policy.issued` consumer subscribes to its queue, and stays up.

The consumer check does not go back down when RabbitMQ drops, because the consumer already reconnects on its own. Taking every pod out of the load balancer would only break `POST /quotes`, which does not need the broker thanks to the outbox.

### Metrics

`/metrics` serves the Prometheus text format:

| Metric | Type | Labels |
| --- | --- | --- |
| `http_server_request_duration_seconds` | histogram | `method`, `route`, `code` |
| `policy_issued_messages_total` | counter | `outcome`: `attached`, `dead_lettered` or `requeued` |
| `go_*`, `process_*` | | Go runtime and process collectors |

- The histogram name follows the OpenTelemetry HTTP semantic conventions.
- `route` is the route template, like `/quotes/{id}`, so the number of series does not grow with the ids.
- Methods outside the HTTP standard become `_OTHER`, so made-up methods cannot create new series either.
- The three outcomes start at zero, so `rate()` works before the first message.

Some useful queries:

```promql
histogram_quantile(0.99, sum by (le, route) (rate(http_server_request_duration_seconds_bucket[5m])))
sum by (route) (rate(http_server_request_duration_seconds_count{code=~"5.."}[5m]))
increase(policy_issued_messages_total{outcome="dead_lettered"}[1h])
```

`/metrics` is served on the same port as the API. In production, the ingress should not expose it to the internet.

### Traces

Tracing uses the OpenTelemetry SDK, configured by the standard [`OTEL_*` environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/):

| Variable | In Compose | Purpose |
| --- | --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://jaeger:4318` | where spans are sent, over OTLP/HTTP |
| `OTEL_SERVICE_NAME` | | overrides the service name, `insurance-quote-api` by default |
| `OTEL_TRACES_EXPORTER` | | `otlp` by default, `console` or `none` to change it |
| `OTEL_TRACES_SAMPLER` | | `parentbased_always_on` by default |
| `OTEL_RESOURCE_ATTRIBUTES` | | extra attributes, like `deployment.environment.name=staging` |

The Go exporter uses HTTPS unless the endpoint says otherwise, so a local collector needs the `http://` prefix. When running the API outside Compose, point it to `http://localhost:4318`.

Spans are created for:

- every request, named after its route (`POST /quotes`), except `/health`, `/ready` and `/metrics`;
- each HTTP call to the catalog (a cache hit makes none);
- each Redis command;
- each publish to RabbitMQ (`publish insurance.events`);
- each `policy.issued` message processed (`process policy.issued`).

Context crosses process boundaries in the W3C `traceparent` header, both in HTTP and in AMQP headers. It also crosses the outbox: the event row stores the trace context of the request, so the relay's publish joins the request's trace even though it runs later.

To see a trace, create a quote and open the Jaeger UI at http://localhost:16686, choose the `insurance-quote-api` service and find the `POST /quotes` trace. After you publish a `policy.issued` for the quote, its `process policy.issued` span shows up too.

PostgreSQL queries have no span of their own: the only pgx instrumentation is a community package, not an official OpenTelemetry one. Each new Redis connection shows a `client` span with the error `unknown subcommand 'maint_notifications'`. The go-redis client asks whether the server supports maintenance notifications, a feature open source Redis does not have, and carries on without it.

## Assumptions

- The challenge does not define the catalog's routes, so the mock serves `GET /products/{id}` and `GET /offers/{id}`.
- The diagram names the queues `insurance-quote-received` and `insurance-policy-created`. Here they are `quote.received` and `policy.issued`, routing keys on the `insurance.events` topic exchange that follow the `domain.event` convention. "Issued" is the word the challenge uses for the policy.
- An offer belongs to a product when `offer.product_id` matches the request and the product lists the offer.
- Amounts are compared in cents, and coverage and assistance names are compared exactly as the catalog spells them.
- The customer fields are free, as the challenge says. The `customer` object must be sent, but none of its fields is required and the email and the date of birth are not format-checked. The quote keeps the seven fields of the challenge: a missing one comes back empty and an unknown one is ignored, like anywhere else in the body.
- A product or offer that does not exist is the client's mistake, so it is a `422`, not a `500`.
- `policy_id` and `quote_id` in `policy.issued` are positive integers, and `issued_at` is an RFC 3339 timestamp.
- `issued_at` is required and logged, but not stored: the quote in the challenge has no field for it.
- `policy.issued` messages are processed one at a time, with a prefetch of 10. Order is not guaranteed after a requeue, and does not need to be: each message touches one quote.
- Authentication belongs to an API gateway with OAuth2 in front of the API. Without it, the sequential id would let anyone list other people's quotes (OWASP API1).
- The credentials in `docker-compose.yml` are for local use only. In production, PostgreSQL would use `sslmode=verify-full`, Redis a password and TLS, and HSTS would be sent by whatever terminates TLS.

## Possible improvements

- Wake the relay with PostgreSQL `LISTEN/NOTIFY` instead of polling every second.
- Give the relay an exponential backoff. Today a long broker outage logs one error per second.
- Deploy to Cloud Run with Terraform. The consumer needs CPU always allocated and at least one instance, because Cloud Run throttles the CPU outside HTTP requests.
