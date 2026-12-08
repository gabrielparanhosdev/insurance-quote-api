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
