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

If port 8080 is taken on your machine, choose another one with `API_PORT`:

```sh
API_PORT=8090 docker compose up -d --build
```

Every port is bound to `127.0.0.1` only.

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
- `415` for a body that is not JSON, and format checks for the e-mail and the date of birth.
- The Swagger UI loads its assets with Subresource Integrity hashes.
- Secrets only come from the environment, and every Compose port is bound to `127.0.0.1`.
- The image is distroless, with no shell or package manager, and runs as a non-root user.

### Tests

The code was written test first. The domain and the use cases are tested without a database, a broker or HTTP, and the adapters against real PostgreSQL and RabbitMQ containers. A contract test checks the real handler responses against [`api/openapi.yaml`](api/openapi.yaml), so the docs cannot drift from the code.

The end to end test calls the same `run(ctx)` as `main`, against PostgreSQL, RabbitMQ, Redis and WireMock. It follows a quote from the `POST` to the issued policy, and stops the API in the middle of attaching a policy. Every production package under `internal/` has 100% coverage. `domaintest` and `testsupport` are test helpers, and `cmd/api` is at 88.6% because `main()` only runs as the real process. The tests were also checked with hand-made mutation testing: break the code on purpose and expect a test to fail.

## Assumptions

- The challenge does not define the catalog's routes, so the mock serves `GET /products/{id}` and `GET /offers/{id}`.
- An offer belongs to a product when `offer.product_id` matches the request and the product lists the offer.
- Amounts are compared in cents, and coverage and assistance names are compared exactly as the catalog spells them.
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
