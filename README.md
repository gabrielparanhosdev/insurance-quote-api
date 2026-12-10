# Insurance Quote API

API REST em Go que recebe cotações de seguro, valida cada uma contra um catálogo de produtos, grava no banco e avisa o serviço de apólices pelo RabbitMQ. Quando o serviço de apólices emite a apólice, a API recebe uma mensagem `insurance-policy-created` e associa o id da apólice à cotação.

```
cliente ──HTTP──▶ API ──HTTP──▶ Catálogo (WireMock, cache em memória e Redis)
                   │
                   ├──SQL──▶ PostgreSQL (quotes + outbox)
                   │
                   ├──publica insurance-quote-received──▶ RabbitMQ ──▶ serviço de apólices
                   └◀──consome insurance-policy-created── RabbitMQ ◀──┘
```

## Como executar

É preciso ter Docker com Compose v2. O Go 1.26 só é necessário para rodar os testes.

```sh
docker compose up -d --build
```

O Compose faz o build da API, sobe PostgreSQL, RabbitMQ, Redis, o mock do catálogo e o Jaeger, roda as migrations do banco e inicia a API quando as dependências estão saudáveis. A API está pronta quando `/ready` responde 200:

```sh
curl localhost:8080/ready
```

```json
{"status":"ready","checks":{"consumer":"up","database":"up"}}
```

O Compose funciona sem arquivo `.env`, com os valores padrão abaixo. Para mudar a porta da API ou as credenciais locais, copie [`.env.example`](.env.example) para `.env` e edite. O Compose lê o `.env` sozinho, e o Git o ignora:

```sh
cp .env.example .env
```

Se a porta 8080 já estiver em uso na sua máquina, defina `API_PORT=8090` no `.env` ou passe a variável só para uma execução:

```sh
API_PORT=8090 docker compose up -d --build
```

Todas as portas escutam apenas em `127.0.0.1`. As credenciais abaixo são as padrão.

| Serviço | Endereço | Credenciais |
| --- | --- | --- |
| API | http://localhost:8080 | |
| Swagger UI | http://localhost:8080/docs/ | |
| Mock do catálogo | http://localhost:8081 | |
| RabbitMQ management | http://localhost:15672 | `quotes` / `quotes` |
| Jaeger UI | http://localhost:16686 | |
| PostgreSQL | localhost:5432, banco `quotes` | `quotes` / `quotes` |
| Redis | localhost:6379 | |

Para parar tudo, rode `docker compose down`. Acrescente `-v` para apagar também os dados do banco e do broker.

## Usando a API

Todas as requisições abaixo, além das do RabbitMQ para emitir uma apólice e ler as filas, estão em [`quotes.http`](quotes.http). O arquivo roda no HTTP Client do IntelliJ IDEA e do GoLand, e no VS Code com a extensão REST Client. Troque `@quoteId` no topo pelo id da cotação que você criou.

### Criar uma cotação

A requisição de exemplo do desafio está em [`cmd/api/testdata/quote_request.json`](cmd/api/testdata/quote_request.json):

```sh
curl -i localhost:8080/quotes \
  -H 'Content-Type: application/json' \
  --data-binary @cmd/api/testdata/quote_request.json
```

```
HTTP/1.1 201 Created
Location: /quotes/1
```

O corpo da resposta é a cotação gravada, com o `id` numérico e `insurance_policy_id` ainda `null`.

Uma cotação que viola as regras do catálogo recebe `422` com todos os problemas de uma vez, no formato de problema da [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457):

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

JSON malformado e campos obrigatórios ausentes recebem `400`, e um corpo que não é JSON recebe `415`.

### Consultar uma cotação

```sh
curl localhost:8080/quotes/1
```

Retorna `200` com a cotação, ou `404` quando o id não existe.

### Cenários do catálogo

O mock do catálogo serve o produto e a oferta do desafio, e mais alguns que violam uma regra cada:

| Produto | Oferta | Resultado |
| --- | --- | --- |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `adc56d77-348c-4bf0-908f-22d402ee715c` | Válida, o exemplo do desafio |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `bdc56d77-348c-4bf0-908f-22d402ee715c` | `422`, oferta inativa |
| `2f3e8a1b-6c4d-4e5f-9a7b-1c2d3e4f5a6b` | `edc56d77-348c-4bf0-908f-22d402ee715c` | `422`, produto inativo |
| `1b2da7cc-b367-4196-8a78-9cfeec21f587` | `cdc56d77-348c-4bf0-908f-22d402ee715c` | `422`, o produto lista a oferta mas o catálogo não a tem |
| qualquer outro id | | `422`, produto ou oferta não encontrado |

## Simulando o serviço de apólices

Depois que uma cotação é criada, uma mensagem `insurance-quote-received` chega na fila `insurance-quote-received`. O serviço de apólices não faz parte deste projeto, então você faz o papel dele pela interface do RabbitMQ.

1. Abra http://localhost:15672 e entre com `quotes` / `quotes`.
2. Em **Queues and Streams**, abra `insurance-quote-received` e use **Get messages** para ver a cotação enviada.
3. Em **Exchanges**, abra `insurance.events` e, em **Publish message**, preencha:
   - **Routing key**: `insurance-policy-created`
   - **Properties**: `content_type` = `application/json`
   - **Payload**, com o `quote_id` da cotação que você criou:

     ```json
     {"policy_id": 756969, "quote_id": 1, "issued_at": "2026-12-08T10:00:00Z"}
     ```

4. Consulte a cotação de novo. Agora ela tem `"insurance_policy_id": 756969`.

A mesma mensagem pode ser publicada pelo terminal, pela API de management:

```sh
curl -u quotes:quotes localhost:15672/api/exchanges/%2F/insurance.events/publish \
  -H 'Content-Type: application/json' \
  -d '{"routing_key":"insurance-policy-created","properties":{"content_type":"application/json"},"payload":"{\"policy_id\":756969,\"quote_id\":1,\"issued_at\":\"2026-12-08T10:00:00Z\"}","payload_encoding":"string"}'
```

Uma mensagem que não pode ser aplicada vai para a fila `insurance-policy-created.dlq` em vez de travar o consumer: JSON inválido, campo ausente, cotação que não existe ou cotação que já tem outra apólice. Publicar a mesma apólice duas vezes não muda nada.

## Rodando os testes

```sh
go test ./...
```

Os testes de integração e end to end sobem containers reais de PostgreSQL, RabbitMQ, Redis e WireMock com [Testcontainers](https://golang.testcontainers.org/), então o Docker precisa estar rodando. Para rodar só os testes de unidade:

```sh
go test -short ./...
```

Para ver a cobertura:

```sh
go test ./... -coverprofile=cover.out
go tool cover -func=cover.out
```

## Arquitetura

O código segue Clean Architecture, também conhecida como Ports and Adapters. As dependências só apontam para dentro: o domínio não conhece a aplicação, e a aplicação não conhece HTTP, PostgreSQL nem RabbitMQ.

```
cmd/api/              composition root: lê a configuração e monta tudo
internal/
  domain/             Quote, Money e as regras do catálogo, sem dependência externa
  application/        casos de uso (CreateQuote, GetQuote, AttachPolicy, OutboxRelay) e as portas que eles usam
  adapter/
    httpapi/          handlers, DTOs, middlewares e a documentação OpenAPI
    catalog/          cliente HTTP do catálogo e suas duas camadas de cache
    postgres/         repositório de cotações e outbox
    rabbitmq/         publisher, consumer e topologia
  config/             variáveis de ambiente, validadas na inicialização
  observability/      logger, métricas e configuração de tracing
  testsupport/        helpers compartilhados pelos testes
migrations/           migrations SQL, rodadas pelo golang-migrate
mocks/catalog/        mappings do WireMock para o catálogo
api/                  contrato OpenAPI e Swagger UI
```

As portas ficam em [`internal/application/ports.go`](internal/application/ports.go), junto do código que as usa, como é idiomático em Go: `Catalog`, `QuoteRepository`, `Outbox`, `EventPublisher` e `PolicyAttacher`. Trocar o PostgreSQL ou o RabbitMQ significa escrever um novo adapter. Os casos de uso não mudam, e são testados com fakes em memória.

### Criando uma cotação

1. O handler decodifica o JSON e confere os campos obrigatórios. Problemas aqui são `400`.
2. `CreateQuote` busca o produto e a oferta pela porta `Catalog`.
3. `domain.ValidateQuote` roda todas as regras e junta todas as violações. Qualquer violação é `422`.
4. O repositório grava a cotação e o evento `insurance-quote-received` dela num único comando SQL.
5. A API responde `201` com a cotação.
6. Em segundo plano, o relay do outbox publica o evento no RabbitMQ.

### Associando uma apólice

1. O consumer recebe `insurance-policy-created` e decodifica a mensagem.
2. `AttachPolicy` grava o id da apólice na cotação com um único `UPDATE` atômico.
3. Só então a mensagem recebe o ack.

## Decisões de design

### HTTP da biblioteca padrão

O roteador é o `ServeMux` do `net/http`, que entende métodos e parâmetros de caminho desde o Go 1.22 (`GET /quotes/{id}`). A API tem poucas rotas, e um framework só acrescentaria uma dependência que, de qualquer forma, ficaria dentro do adapter HTTP.

### Dinheiro em centavos

`domain.Money` é um `int64` em centavos. Os valores chegam no JSON como float e são arredondados para o centavo mais próximo uma única vez, na borda. Floats não somam de forma exata (`0.1 + 0.2 != 0.3`), e uma das regras compara a soma das coberturas com o total informado.

### Regras como specifications

Cada regra do catálogo é um tipo que implementa `domain.QuoteRule`, e [`DefaultQuoteRules()`](internal/domain/rules.go) lista todas:

| Regra | Verifica |
| --- | --- |
| `ActiveCatalogRule` | o produto e a oferta estão ativos |
| `OfferBelongsToProductRule` | a oferta aponta para o produto e o produto lista a oferta |
| `CoverageAmountRule` | existe pelo menos uma cobertura e todo valor é positivo |
| `CoveragesRule` | toda cobertura é oferecida e não passa do máximo |
| `AssistancesRule` | toda assistência é oferecida |
| `PremiumRangeRule` | o prêmio mensal está entre o mínimo e o máximo da oferta |
| `CoverageTotalRule` | a soma das coberturas é igual a `total_coverage_amount` |

Uma regra nova é um tipo novo adicionado à lista, sem mexer nas outras. Todas as regras rodam sempre, então o cliente recebe todos os problemas num único `422` e corrige tudo numa só tentativa. Cada violação traz o campo, a mensagem e o valor rejeitado.

### Erros na RFC 9457

Todo erro é `application/problem+json`. Um `500` só diz qual operação falhou, como `unexpected error while creating the quote`. A causa real vai apenas para o log, então nada interno vaza para o cliente.

### Cache do catálogo em duas camadas

Cada camada é um decorator que implementa a mesma porta `Catalog`, empilhado no `main.go`:

1. **Em memória, 30 segundos**, por instância. Buscas simultâneas do mesmo id compartilham uma única chamada com `singleflight`.
2. **Redis, 5 minutos**, compartilhado por todas as instâncias, então uma frota de pods chama o catálogo uma vez, e não uma vez por pod.
3. **O próprio catálogo**, por HTTP com timeout de 2 segundos.

Só respostas de sucesso entram no cache, então um "não encontrado" é sempre consultado de novo. Se o Redis estiver fora ou devolver uma entrada corrompida, a API loga um aviso e consulta o catálogo. O cache é uma otimização, nunca um motivo para falhar uma cotação. O Redis guarda o JSON do próprio catálogo sob uma chave versionada (`catalog:v2:product:{id}`), então dois deploys com structs de domínio diferentes podem compartilhá-lo.

### Schema do PostgreSQL

A tabela `quotes` usa `BIGINT GENERATED ALWAYS AS IDENTITY` para o id numérico, `BIGINT` em centavos para os valores, `JSONB` para as coberturas e o cliente, e `TEXT[]` para as assistências. As migrations rodam num container próprio antes de a API subir, como um job do Kubernetes antes de um deploy, então a API nunca altera o schema.

### Transactional outbox

Gravar a cotação e publicar no RabbitMQ não podem ser uma única transação. Se a publicação acontecesse durante a requisição, uma queda do broker deixaria uma cotação gravada sem evento, ou responderia `500` para uma cotação que foi salva.

Em vez disso, a cotação e uma linha `insurance-quote-received` na tabela `outbox` são inseridas por um único comando SQL com duas CTEs, então ou as duas existem ou nenhuma existe. O id do evento vem do `uuidv7()` nativo do PostgreSQL, que é ordenado por tempo.

Um relay roda dentro da API. A cada segundo, ele pega até 100 eventos com `FOR UPDATE SKIP LOCKED`, publica um por um, espera a confirmação do broker e apaga cada um. No primeiro erro ele para e tenta de novo no ciclo seguinte. Várias instâncias podem rodar o relay sem pegar o mesmo evento, e uma cotação é criada mesmo com o broker fora: o evento espera no banco.

### Publicando insurance-quote-received

O evento vai para o exchange topic `insurance.events` com a routing key `insurance-quote-received`, e cai na quorum queue de mesmo nome.

| Propriedade | Valor |
| --- | --- |
| `content_type` | `application/json` |
| `delivery_mode` | `2` (persistente) |
| `message_id` | o id do evento no outbox, o mesmo em toda nova tentativa |
| `type` | `insurance-quote-received` |
| `timestamp` | quando o evento foi escrito no outbox, junto com a cotação |
| header `traceparent` | o trace context W3C da requisição que criou a cotação |

O corpo é a cotação, no mesmo formato do `GET /quotes/{id}`. Veja [`quote_received.json`](internal/adapter/rabbitmq/testdata/quote_received.json).

O canal roda em modo confirm, então uma mensagem só conta como enviada quando o broker confirma. A entrega é at least once: se a API parar entre a confirmação e o delete, o evento é publicado de novo com o mesmo `message_id`, que os consumidores usam para descartar duplicatas.

### Consumindo insurance-policy-created

| Nome | Tipo | Função |
| --- | --- | --- |
| `insurance-policy-created` | quorum queue, ligada a `insurance.events` | mensagens do serviço de apólices |
| `insurance.events.dlx` | exchange direct | recebe o que a fila manda para dead letter |
| `insurance-policy-created.dlq` | quorum queue | mensagens que não puderam ser aplicadas |

Toda falha é permanente ou transitória:

- **Permanente**: JSON inválido, campo ausente, cotação que não existe ou cotação que já tem outra apólice. A mensagem é rejeitada sem requeue e vai direto para a DLQ.
- **Transitória**, como o banco fora do ar: a mensagem volta para a fila. O `x-delivery-limit` é 5, então depois da sexta tentativa ela também vai para a DLQ, em vez de ficar em loop para sempre.

O dead lettering usa a estratégia `at-least-once` com overflow `reject-publish`, então o broker não perde a mensagem no caminho para a DLQ.

O `UPDATE` mantém a primeira apólice com `coalesce`: a mesma apólice de novo não muda nada, nem o `updated_at`, e uma diferente retorna `ErrPolicyAlreadyAttached`. Ler e depois escrever deixaria uma janela entre duas instâncias, e um único comando não deixa.

O consumer tem a própria conexão, com prefetch de 10. Se perder a conexão, ele tenta de novo depois de 1, 2, 4 e até 30 segundos. No `SIGTERM`, a mensagem em andamento termina e recebe o ack, e as que ainda estão no buffer do prefetch voltam para a fila.

### Configuração

Tudo vem de variáveis de ambiente, validadas por `config.Load()` na inicialização. Um valor errado impede a API de subir antes de atender qualquer requisição, com todos os problemas numa única mensagem.

| Variável | Padrão |
| --- | --- |
| `PORT` | `8080` |
| `DATABASE_URL` | obrigatória |
| `RABBITMQ_URL` | obrigatória |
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

### Segurança

A API foi revisada com base no OWASP API Security Top 10:

- Timeouts do servidor para headers, leitura, escrita e conexões ociosas, e limite de 1 MiB no corpo da requisição.
- `Cache-Control: no-store`, `Content-Security-Policy: frame-ancestors 'none'` e `X-Content-Type-Options: nosniff` em toda resposta.
- `415` para um corpo que não é JSON.
- O Swagger UI carrega seus assets com hashes de Subresource Integrity.
- Segredos só vêm do ambiente, e toda porta do Compose escuta apenas em `127.0.0.1`.
- A imagem é distroless, sem shell nem gerenciador de pacotes, e roda com um usuário que não é root.

### Testes

O código foi escrito com testes primeiro. O domínio e os casos de uso são testados sem banco, sem broker e sem HTTP, e os adapters contra containers reais de PostgreSQL e RabbitMQ. Um teste de contrato compara as respostas reais dos handlers com o [`api/openapi.yaml`](api/openapi.yaml), então a documentação não tem como se afastar do código.

O teste end to end chama o mesmo `run(ctx)` do `main`, contra PostgreSQL, RabbitMQ, Redis e WireMock. Ele acompanha uma cotação do `POST` até a apólice emitida, e para a API no meio da associação de uma apólice. Todo pacote de produção em `internal/` tem 100% de cobertura. `domaintest` e `testsupport` são helpers de teste, e `cmd/api` está em 88,6% porque `main()` só roda como o processo real. Os testes também foram conferidos com testes de mutação feitos à mão: quebrar o código de propósito e esperar que algum teste falhe.

## Observabilidade

### Logs

Os logs são linhas JSON no stdout, escritas com `log/slog`, com os campos do padrão syslog ([RFC 5424](https://www.rfc-editor.org/rfc/rfc5424)):

```json
{"timestamp":"2026-12-08T20:12:15.504157Z","level":"informational","msg":"request completed","hostname":"f341320d41d3","app_name":"insurance-quote-api","procid":"1","msgid":"http.request","method":"POST","route":"/quotes","path":"/quotes","status":201,"duration_ms":62.774,"severity":6,"request_id":"RVX2HUX3GJGUYZ6AKV3QWU3ZUI","trace_id":"d68bb2d9a8111ef3f3ed212d236a3bd5","span_id":"68ad5bcec3a4b9d8"}
```

- `level` e `severity` usam as 8 severidades do syslog, de `emergency` (0) a `debug` (7).
- `msgid` identifica o evento e nunca muda, mesmo que o texto da mensagem mude. Alertas e buscas devem usá-lo.
- `request_id` está em toda linha escrita durante uma requisição, e `trace_id` e `span_id` em toda linha escrita dentro de um span.

| `msgid` | Nível | Quando |
| --- | --- | --- |
| `server.listening` | notice | a API subiu |
| `server.shutting_down` | notice | a API recebeu `SIGTERM` |
| `server.failed` | critical | a API não conseguiu subir ou parou com erro |
| `http.request` | informational | uma requisição terminou, com método, rota, status e duração |
| `quote.create_failed`, `quote.get_failed` | error | uma requisição respondeu `500` |
| `readiness.check_failed` | warning | uma verificação do `/ready` está fora |
| `catalog.cache.read_failed`, `catalog.cache.write_failed`, `catalog.cache.invalid_entry`, `catalog.cache.encode_failed` | warning | o Redis falhou e a API foi ao catálogo |
| `outbox.relay_failed` | error | o relay não conseguiu publicar |
| `policy.attached` | informational | uma apólice foi gravada na cotação |
| `policy.dead_lettered` | warning | uma mensagem `insurance-policy-created` foi para a DLQ |
| `policy.requeued` | error | uma mensagem `insurance-policy-created` voltou para a fila |
| `policy.consumer.disconnected` | error | o consumer perdeu o RabbitMQ e vai tentar de novo |
| `tracing.failed`, `tracing.flush_failed` | warning | spans não puderam ser exportados |

As linhas `http.request` de `/health`, `/ready` e `/metrics` são escritas em `debug`, abaixo do nível padrão. Probes e scrapes rodam a cada poucos segundos e esconderiam o tráfego real.

### Request id

Toda resposta tem o header `X-Request-ID`. O id enviado pelo cliente é mantido quando tem de 1 a 64 letras, dígitos, `.`, `_` ou `-`. Caso contrário a API gera um, então um header malicioso não consegue forjar nem quebrar linhas de log. Envie seu próprio id para achar sua requisição nos logs:

```sh
curl -i localhost:8080/quotes/1 -H 'X-Request-ID: my-request-1'
docker compose logs api | grep my-request-1
```

### Health e readiness

| Rota | Tipo | Responde |
| --- | --- | --- |
| `/health` | liveness | `200` enquanto o processo está rodando |
| `/ready` | readiness | `200` quando todas as verificações estão de pé, `503` caso contrário, com cada verificação como `up` ou `down` |

O `/ready` tem duas verificações:

- `database` faz ping no PostgreSQL a cada chamada, com timeout de 2 segundos.
- `consumer` fica `up` depois da primeira vez que o consumer de `insurance-policy-created` se inscreve na fila, e continua assim.

A verificação do consumer não volta para `down` quando o RabbitMQ cai, porque o consumer já se reconecta sozinho. Tirar todos os pods do load balancer só quebraria o `POST /quotes`, que graças ao outbox não precisa do broker.

### Métricas

O `/metrics` serve o formato texto do Prometheus:

| Métrica | Tipo | Labels |
| --- | --- | --- |
| `http_server_request_duration_seconds` | histogram | `method`, `route`, `code` |
| `policy_issued_messages_total` | counter | `outcome`: `attached`, `dead_lettered` ou `requeued` |
| `go_*`, `process_*` | | coletores do runtime do Go e do processo |

- O nome do histograma segue as convenções semânticas de HTTP do OpenTelemetry.
- `route` é o template da rota, como `/quotes/{id}`, então o número de séries não cresce com os ids.
- Métodos fora do padrão HTTP viram `_OTHER`, então métodos inventados também não criam séries novas.
- Os três outcomes começam em zero, então o `rate()` funciona antes da primeira mensagem.

Algumas queries úteis:

```promql
histogram_quantile(0.99, sum by (le, route) (rate(http_server_request_duration_seconds_bucket[5m])))
sum by (route) (rate(http_server_request_duration_seconds_count{code=~"5.."}[5m]))
increase(policy_issued_messages_total{outcome="dead_lettered"}[1h])
```

O `/metrics` é servido na mesma porta da API. Em produção, o ingress não deve expô-lo para a internet.

### Traces

O tracing usa o SDK do OpenTelemetry, configurado pelas [variáveis de ambiente `OTEL_*`](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/) padrão:

| Variável | No Compose | Função |
| --- | --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://jaeger:4318` | para onde os spans são enviados, via OTLP/HTTP |
| `OTEL_SERVICE_NAME` | | substitui o nome do serviço, `insurance-quote-api` por padrão |
| `OTEL_TRACES_EXPORTER` | | `otlp` por padrão, `console` ou `none` para mudar |
| `OTEL_TRACES_SAMPLER` | | `parentbased_always_on` por padrão |
| `OTEL_RESOURCE_ATTRIBUTES` | | atributos extras, como `deployment.environment.name=staging` |

O exporter do Go usa HTTPS a menos que o endpoint diga o contrário, então um collector local precisa do prefixo `http://`. Ao rodar a API fora do Compose, aponte para `http://localhost:4318`.

São criados spans para:

- toda requisição, com o nome da rota (`POST /quotes`), exceto `/health`, `/ready` e `/metrics`;
- cada chamada HTTP ao catálogo (um acerto no cache não gera nenhuma);
- cada comando do Redis;
- cada publicação no RabbitMQ (`publish insurance.events`);
- cada mensagem `insurance-policy-created` processada (`process insurance-policy-created`).

O contexto atravessa os limites entre processos no header W3C `traceparent`, tanto no HTTP quanto nos headers AMQP. Ele também atravessa o outbox: a linha do evento guarda o trace context da requisição, então a publicação feita pelo relay entra no trace da requisição mesmo rodando depois.

Para ver um trace, crie uma cotação e abra o Jaeger UI em http://localhost:16686, escolha o serviço `insurance-quote-api` e procure o trace `POST /quotes`. Depois que você publica um `insurance-policy-created` para a cotação, o span `process insurance-policy-created` também aparece.

As queries do PostgreSQL não têm span próprio: a única instrumentação do pgx é um pacote da comunidade, não um oficial do OpenTelemetry. Cada nova conexão do Redis mostra um span `client` com o erro `unknown subcommand 'maint_notifications'`. O cliente go-redis pergunta se o servidor suporta notificações de manutenção, um recurso que o Redis open source não tem, e segue sem ele.

## Premissas

- O desafio não define as rotas do catálogo, então o mock serve `GET /products/{id}` e `GET /offers/{id}`.
- Os nomes das filas `insurance-quote-received` e `insurance-policy-created` vêm do diagrama do desafio e são tratados como contrato com o serviço de apólices. Cada fila usa o próprio nome como routing key. O diagrama não define exchange, então os dois eventos passam pelo exchange topic `insurance.events`.
- Uma oferta pertence a um produto quando `offer.product_id` bate com a requisição e o produto lista a oferta.
- Os valores são comparados em centavos, e os nomes de coberturas e assistências são comparados exatamente como o catálogo os escreve.
- Os campos do cliente são livres, como o desafio diz. O objeto `customer` precisa ser enviado, mas nenhum dos seus campos é obrigatório, e o e-mail e a data de nascimento não têm o formato validado. A cotação guarda os sete campos do desafio: um ausente volta vazio e um desconhecido é ignorado, como em qualquer outra parte do corpo.
- Um produto ou oferta que não existe é erro do cliente, então é `422`, não `500`.
- `policy_id` e `quote_id` em `insurance-policy-created` são inteiros positivos, e `issued_at` é um timestamp RFC 3339.
- `issued_at` é obrigatório e vai para o log, mas não é gravado: a cotação do desafio não tem campo para ele.
- As mensagens `insurance-policy-created` são processadas uma de cada vez, com prefetch de 10. A ordem não é garantida depois de um requeue, e não precisa ser: cada mensagem mexe em uma só cotação.
- A autenticação fica num API gateway com OAuth2 na frente da API. Sem ele, o id sequencial deixaria qualquer um listar cotações de outras pessoas (OWASP API1).
- As credenciais do `docker-compose.yml` são só para uso local. Em produção, o PostgreSQL usaria `sslmode=verify-full`, o Redis senha e TLS, e o HSTS seria enviado por quem termina o TLS.

## Melhorias possíveis

- Acordar o relay com `LISTEN/NOTIFY` do PostgreSQL em vez de consultar a cada segundo.
- Dar ao relay um backoff exponencial. Hoje uma queda longa do broker gera um erro de log por segundo.
- Fazer o deploy no Cloud Run com Terraform. O consumer precisa de CPU sempre alocada e de pelo menos uma instância, porque o Cloud Run limita a CPU fora das requisições HTTP.
