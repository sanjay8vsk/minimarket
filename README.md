# MiniMarket

![CI](https://github.com/sanjay8vsk/minimarket/actions/workflows/ci.yml/badge.svg)

A small marketplace REST API built with **Go** and **PostgreSQL**. MiniMarket is a learning project focused on building reliable API endpoints, relational data modelling, input validation, and safe database operations.

## Project status

The API currently supports creating, listing, searching, viewing, and purchasing marketplace items.

| Feature | Status |
|---|---|
| PostgreSQL connection and schema | Complete |
| HTTP server with graceful shutdown | Complete |
| Health and readiness endpoints | Complete |
| Create an item | Complete |
| List available items with pagination | Complete |
| Search available items by title | Complete |
| Get an item by ID | Complete |
| Purchase an item safely under concurrent requests | Complete |
| Authentication and authorisation | Planned |
| GitHub Actions CI | Complete |

## Technology stack

- **Go 1.24**
- **Chi** – HTTP routing
- **PostgreSQL 17** – relational database
- **pgx** – PostgreSQL driver and connection pool
- **Docker Compose** – development environment

## Running the project

The API runs inside the `app` container, next to PostgreSQL. Go does not need to be installed on your computer.

### Option 1: GitHub Codespaces

Open the repository in a Codespace. The containers start automatically, and the terminal is already inside the `app` container. Create the database table, then continue with [Start the API](#start-the-api):

```bash
docker compose exec -T db psql -U minimarket -d minimarket < migrations/000001_create_items.up.sql
```

Do not run `docker compose up` or `docker compose down` in the Codespace terminal, because they can replace or stop the container you are working in.

### Option 2: Docker on your computer

You need Docker with Docker Compose. Start the containers, create the database table, and open a shell in the `app` container:

```bash
git clone https://github.com/sanjay8vsk/minimarket.git
cd minimarket
docker compose up -d --build
docker compose exec -T db psql -U minimarket -d minimarket < migrations/000001_create_items.up.sql
docker compose exec app bash
```

### Start the API

In the `app` container:

```bash
go run ./cmd/api
```

Then open a second terminal in the `app` container and check that it works. With Docker on your computer, run `docker compose exec app bash` again to open one.

```bash
curl http://localhost:8080/health   # {"status":"ok"}
curl http://localhost:8080/ready    # {"status":"ready"}
```

The Compose file does not publish any ports, so these addresses work inside the `app` container only. Codespaces also forwards port 8080 to your browser.

### Configuration

The Compose file sets both variables for development.

| Variable | Description |
|---|---|
| `DATABASE_URL` | PostgreSQL connection URL. Required |
| `HTTP_ADDR` | Address the API listens on. Defaults to `:8080` |

### Stop the containers

With Docker on your computer, run this outside the container:

```bash
docker compose down
```

`docker compose down -v` also deletes the development database.

## API endpoints

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/health` | Check whether the API process is running |
| `GET` | `/ready` | Check whether PostgreSQL is reachable |
| `POST` | `/api/v1/items` | Create an item |
| `GET` | `/api/v1/items` | List available items |
| `GET` | `/api/v1/items/search?q=phone` | Search available items by title |
| `GET` | `/api/v1/items/{id}` | Get one item, available or sold |
| `POST` | `/api/v1/items/{id}/buy` | Purchase an available item |

### Create an item

```bash
curl -X POST http://localhost:8080/api/v1/items \
  -H "Content-Type: application/json" \
  -d '{
    "seller_id": "550e8400-e29b-41d4-a716-446655440000",
    "title": "MacBook Air M2",
    "description": "Good condition",
    "price": "650.00"
  }'
```

The response has status `201`:

```json
{
  "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
  "seller_id": "550e8400-e29b-41d4-a716-446655440000",
  "title": "MacBook Air M2",
  "description": "Good condition",
  "price": "650.00",
  "status": "available",
  "created_at": "2026-12-28T12:00:00Z"
}
```

Prices are decimal strings, to avoid floating-point precision problems.

### List items

```bash
curl "http://localhost:8080/api/v1/items?limit=20&offset=0"
```

Returns available items as a JSON array, newest first. `limit` defaults to 20 and can be at most 100. `offset` defaults to 0.

### Search items

```bash
curl "http://localhost:8080/api/v1/items/search?q=macbook"
```

Finds the text anywhere in an item's title and ignores upper and lower case. The search text is required and can have at most 200 characters. `limit` and `offset` work as in the list.

### Get an item

```bash
curl http://localhost:8080/api/v1/items/7c9e6679-7425-40de-944b-e07fc1f90ae7
```

Replace the example ID with one from the create or list response.

### Purchase an item

```bash
curl -X POST http://localhost:8080/api/v1/items/7c9e6679-7425-40de-944b-e07fc1f90ae7/buy \
  -H "Content-Type: application/json" \
  -d '{
    "buyer_id": "11111111-2222-4333-8444-555555555555"
  }'
```

A successful purchase returns status `200` with the item, and changes the item's status to `sold`.

| Status | Meaning |
|---|---|
| `200` | Purchase successful |
| `400` | Invalid request or buyer is the seller |
| `404` | Item does not exist |
| `409` | Item has already been sold |

### Errors

Errors on the item endpoints are JSON, such as `{"error":"title is required"}`.

| Status | Meaning |
|---|---|
| `400` | The input is not valid |
| `404` | There is no item with this ID |
| `409` | The item has already been sold (purchase endpoint) |
| `500` | Unexpected error. Details are written to the server log only |

## Running tests

In the `app` container:

```bash
go test ./...
go test -race ./...
go vet ./...
```

The handler tests need no database. The PostgreSQL tests are skipped unless `TEST_DATABASE_URL` is set. To run them, first create a separate test database. With Docker on your computer, run this outside the container:

```bash
docker compose exec db createdb -U minimarket minimarket_test
```

Then, in the `app` container:

```bash
export TEST_DATABASE_URL="postgres://minimarket:minimarket_dev_password@db:5432/minimarket_test?sslmode=disable"
go test -v ./internal/item
```

Each PostgreSQL test runs the migration in its own temporary schema and deletes that schema afterwards.

## Design choices

- **Parameterized SQL:** user input is always sent as query parameters and is never added to the SQL text.
- **Exact prices:** prices are stored as PostgreSQL `NUMERIC(12,2)` and sent as strings.
- **Database constraints:** the schema enforces positive prices and valid combinations of status and buyer.
- **Safe purchases:** each purchase runs in a PostgreSQL transaction. `SELECT ... FOR UPDATE` locks the item row until the transaction finishes, so competing buyers wait and then see the updated status. This prevents more than one buyer from successfully purchasing the same item. An integration test sends 50 simultaneous purchase requests for one item against a real PostgreSQL database and verifies exactly one success and 49 conflicts.
- **Stable ordering:** list and search sort by creation time, then by ID, so items with the same time always keep the same order.
- **Literal search text:** `%`, `_`, and `\` are escaped, so a search for `100%` does not match `100 kr`.
- **Separate layers:** handlers depend on small interfaces, so they can be tested without a database. The SQL is tested against a real PostgreSQL.
- **Request context:** database queries stop when the client cancels the request.
- **Two health checks:** `/health` ignores the database, because restarting the API would not fix a database problem. `/ready` checks it.
- **Graceful shutdown:** the server finishes active requests, for up to 10 seconds, before it closes the database pool.

## Current limitations

- There is no login, so clients can currently submit arbitrary `seller_id` and `buyer_id` values. The self-purchase check is not an authentication or authorisation boundary.
- Search reads every item, so it would need an index for a large marketplace.
- The credentials in the Compose file are for local development only.

## Project structure

```text
.
├── .devcontainer/       # GitHub Codespaces configuration
├── cmd/api/             # API entry point
├── internal/
│   ├── database/        # PostgreSQL connection
│   ├── handler/         # HTTP handlers and routing
│   └── item/            # Item model and repository
├── migrations/          # Database schema
├── docker-compose.yml
└── Dockerfile
```
