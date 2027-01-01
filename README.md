# theTicketing

[![Go](https://github.com/OlayiwolaSherrifSalawu/theTicketing/actions/workflows/go.yml/badge.svg)](https://github.com/OlayiwolaSherrifSalawu/theTicketing/actions/workflows/go.yml)

**Live demo:** [theticketing-nbrg.onrender.com](https://theticketing-nbrg.onrender.com). It runs on a free plan, so the first visit after a quiet spell can take up to a minute.

An event ticketing platform written in Go. People browse and search events, organizers publish and manage their own events, and attendees book and cancel tickets. Concurrent buyers can never oversell an event.

The backend is a JSON API built on the standard library's `net/http` router and PostgreSQL. Server-rendered pages use Go templates, htmx and Tailwind, with no client-side framework.

**Contents:** [Features](#features) · [Tech stack](#tech-stack) · [Getting started](#getting-started) · [Configuration](#configuration) · [Deploying to Render](#deploying-to-render) · [Architecture](#architecture) · [API reference](#api-reference) · [Testing](#testing) · [Project structure](#project-structure) · [Roadmap](#roadmap)

---

## Features

- **Accounts:** sign up with email or Google, log in, log out, reset a forgotten password and delete your account. Passwords are hashed with bcrypt. Sessions use a JWT held in an httpOnly cookie or sent as a Bearer token.
- **Events:**
  - Anyone can browse events, search by name or location, filter by category and page through results.
  - Logged-in users can publish events.
  - Only the organizer can edit or delete an event.
- **Private events:** hidden from every listing. Only the organizer, people with the invite link and ticket holders can open or book one. The link can be replaced at any time.
- **Friends:** add people by username or with a link; nothing is shared until they accept. Friends see which events the other is going to, on the calendar, on event pages and on the Friends page. Anyone can switch that off for themselves.
- **Invitations:** invite a friend on the site, or send the event by WhatsApp or as a link.
- **Livestreams:** an event can carry a link to its stream.
- **Near you:** finds events around a place or the visitor's location, filtered by category, price, date and distance. It combines events published here with listings from Eventbrite and Luma, which link back to the original. It covers 40 cities in Nigeria, Ghana, Kenya, Uganda, Tanzania, Rwanda and South Africa.
- **Event links:** members can paste a link to an event we missed. The page's own event data fills in the form, and the listing shows on Near you, marked as shared by a member. Members can report a bad link; three reports hide it until the moderator keeps or removes it, and a removed link can't be added again.
- **Ticket booking:**
  - Book 1–10 seats per order.
  - View your bookings.
  - Cancel a booking to release its seats.
  - Events that have started are locked.
- **No overselling.** Seat counts are decremented with one conditional `UPDATE`, so simultaneous buyers can't take the same last seat. A test checks this with 20 concurrent buyers and 10 seats.
- **Web app:** server-rendered pages for browsing, event details, booking, creating and editing events, My Events and My Tickets. They use htmx for partial updates, and work on phones.
- **Timetable design:** the home page is a calendar. Each category has its own colours, and the whole page changes to them as you pick a day, filter or open an event. Animations are switched off for visitors who ask their device for less motion.
- **Artist import:** a seed command loads an external artist and tour-date dataset as events, and is safe to rerun.
- **Hardening:**
  - input validation with field-level JSON errors
  - security headers
  - panic recovery
  - startup refuses a weak JWT secret

## Tech stack

| Layer | Tools |
|---|---|
| Language | Go 1.26 (`net/http` with method + path-pattern routing) |
| Database | PostgreSQL 16, [`lib/pq`](https://github.com/lib/pq), [`golang-migrate`](https://github.com/golang-migrate/migrate) for schema migrations |
| Auth | [`golang-jwt/jwt/v5`](https://github.com/golang-jwt/jwt) (HS256), `bcrypt` |
| Frontend | `html/template`, [htmx](https://htmx.org) (vendored), Tailwind CSS v4, [Archivo](https://github.com/Omnibus-Type/Archivo) (self-hosted) |
| Tooling | Docker Compose, [Air](https://github.com/air-verse/air) live reload, GitHub Actions CI |

## Getting started

### Option A: Docker Compose (everything in containers)

```bash
export JWT="$(openssl rand -base64 48)"   # signing key, at least 32 bytes
docker compose up --build
```

The app runs at **http://localhost:8080**, with Air rebuilding it whenever a file changes. Postgres is published on `localhost:5433`, and migrations run automatically.

### Option B: Run Go locally, Postgres in Docker

Prerequisites: Go 1.26+ and Docker.

```bash
docker compose up -d postgres-db           # Postgres on localhost:5433
cp config.env.example config.env           # then set JWT= in config.env
go run ./cmd                               # http://localhost:4000
```

Migrations in [`database/`](database/) run when the server starts. Use `-port` to change the listen address, for example `go run ./cmd -port :5000`.

### Optional: seed events from the artist dataset

```bash
go run ./cmd/seed -source <dataset-index-url>
```

The seeder expects an index document that links to `artists`, `locations`, `dates` and `relation` endpoints, in the Groupie Trackers format. Artists that are already imported are skipped. The original public host (`groupietrackers.herokuapp.com`) is offline, so pass a mirror with `-source`.

### Rebuilding the CSS

`web/static/css/output.css` is committed, so you only need this step after changing `web/static/input.css` or the classes in templates. The colours, fonts and components are all in `input.css`:

```bash
npm install
npx @tailwindcss/cli -i web/static/input.css -o web/static/css/output.css --watch
```

## Configuration

Settings come from environment variables. If a `config.env` file exists in the working directory, it is loaded first; real environment variables take precedence over it. [`config.env.example`](config.env.example) lists every setting.

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DatabaseURL` | no | – | Connection string of a hosted PostgreSQL such as [Neon](https://neon.com), used in place of the settings below. It must be the direct connection, not the pooled one, because migrations need a session. The server's certificate is always checked unless the string sets another `sslmode` than `require` |
| `Host`, `Port`, `User`, `Password`, `Database` | unless `DatabaseURL` is set | – | PostgreSQL connection |
| `SSLMode` | no | `prefer` | `disable`, `allow`, `prefer`, `require`, `verify-ca` or `verify-full` |
| `JWT` | yes | – | HS256 signing key of **at least 32 bytes**. The server won't start without it |
| `CookieSecure` | no | `true` | Set to `false` only if a browser rejects Secure cookies on plain-http localhost |
| `AdminEmail` | no | – | Email of the account that moderates shared links at `/admin/links`. Sign up with it **before** setting this: emails aren't verified, so whoever holds that account is the moderator |
| `ContactEmail` | no | – | Address shown publicly on the terms and privacy pages, for questions and requests to delete an account |
| `BrevoAPIKey`, `EmailFrom` | no | – | A [Brevo](https://www.brevo.com) API key and a sender address verified there, for password reset emails. Without both, the reset pages are off |
| `GoogleClientID`, `GoogleClientSecret` | no | – | An OAuth client for [signing in with Google](#signing-in-with-google). Without both, there is no Google button |
| `SiteURL` | no | `RENDER_EXTERNAL_URL`, then `http://localhost:4000` | The public address that links in emails, and Google, point back to. Set it if you use your own domain |
| `PORT` | no | `4000` | HTTP port to listen on. Hosting platforms set this. It is separate from the database's `Port`, and the `-port` flag overrides both |
| `SeedDemo` | no | – | `true` publishes a set of sample events at startup, owned by an account nobody can log in to. Each one is republished once it has passed, so a demo never runs out of upcoming events. They are labelled as samples, can't be booked, and only reach the home page when there is nothing real to show |

### Signing in with Google

1. In the [Google Cloud console](https://console.cloud.google.com/auth/overview), create a project and fill in the app's name and contact email. Choose **External** as the audience.
2. Under **Clients**, create a client of type **Web application**. Add the site's address followed by `/auth/google/callback` as an authorized redirect URI, for example `https://theticketing-nbrg.onrender.com/auth/google/callback` or `http://localhost:4000/auth/google/callback`. It must match `SiteURL` exactly.
3. Set `GoogleClientID` and `GoogleClientSecret`. Google shows the secret only once.
4. Under **Audience**, publish the app, so it isn't limited to test users.

## Deploying to Render

[`render.yaml`](render.yaml) is a Render Blueprint. It defines the web service, built from the [`Dockerfile`](Dockerfile), and a managed PostgreSQL 16 database.

1. In the Render dashboard choose **New → Blueprint** and select this repository.
2. Render creates the database and the service. It generates the `JWT` secret, wires the database settings in from the database, and turns on `SeedDemo`.
3. On startup the app runs its migrations and publishes the sample events. Render waits for `GET /healthz`, which reports whether the database is reachable, before it sends traffic.

Pushes to `main` redeploy automatically.

- **The database is private.** It accepts connections only from Render's internal network.
- **Password reset emails need two settings.** Create a free Brevo account, verify a sender address, and add `BrevoAPIKey` and `EmailFrom` in the service's Environment tab. The site uses Brevo's web API because free Render services can't reach SMTP ports. If Brevo's "Block unknown IP addresses" setting is on, it refuses the site's requests.
- **Free-plan limits:**
  - Free web services sleep after a period without traffic, so the first request after that takes a while.
  - Free Render databases [expire after 30 days](https://render.com/docs/free) and are deleted two weeks later. To keep the data, upgrade, or move it to another host:
    1. Create an empty database there, and suspend the web service so nothing changes during the copy.
    2. Allow your own IP address under the Render database's inbound rules, and run `bash scripts/copy-database.sh`. It needs Docker. It asks for both connection strings, keeps a backup file, and compares the row counts.
    3. Set `DatabaseURL` in the service's Environment tab and resume it. Removing the variable goes back to the old database.

The `Dockerfile` has two targets. The default is a small production image: a static binary on distroless, running as a non-root user. `docker compose` uses the `dev` target, which runs live reload with `air`.

## Architecture

```mermaid
flowchart LR
    Browser["Browser (htmx pages)"] --> MW
    Client["API client"] --> MW
    subgraph app["Go server: cmd"]
        MW["Middleware: recover, headers, logging, auth"] --> H["Handlers: internal/web"]
        H --> T["Templates: web"]
        H --> A["Accounts: internal/accounts"]
        H --> K["Ticketing: internal/ticketing"]
        H --> N["Discovery: internal/discovery"]
        H --> R["Friends: internal/friends"]
    end
    A --> DB
    K --> DB
    R --> DB
    N --> DB[("PostgreSQL")]
    N --> Sites["Luma, Eventbrite, shared links"]
    Seed["cmd/seed"] --> F["Dataset: internal/seed"] --> DB
```

**Request flow:**
1. The middleware chain recovers from panics, sets security headers and logs the request. On protected routes, `RequireAuthentication` validates the JWT against the account it names, and puts the user in the request context.
2. The handler decodes the body and calls the **app** layer of the area it needs, such as `Book` in `internal/ticketing/app`.
3. The app layer checks the area's rules, which live in its **domain** package, and then its **postgres** store. Invalid input returns `422` with the field name. Other failures are named errors such as `ErrNotFound`, `ErrForbidden`, `ErrSoldOut` and `ErrEventStarted`, never raw driver errors.
4. One function, `storeError`, maps those errors to HTTP statuses, so every endpoint reports errors the same way.

**Design decisions:**
- **Booking cannot oversell.** `Bookings.Book` runs this inside a transaction:
  ```sql
  UPDATE events SET available_tickets = available_tickets - $qty
  WHERE id = $1 AND available_tickets >= $qty AND start_time > now()
  RETURNING price_cents
  ```
  Postgres locks the row. A second buyer waits on the lock and then re-checks the `WHERE` clause against the committed seat count. If no row is updated, a follow-up read decides between *not found*, *started* and *sold out*. A `CHECK (available_tickets BETWEEN 0 AND total_capacity)` constraint backs this up at the schema level.
- **Ownership checks happen in the query.** Updates and deletes filter on `WHERE id = $1 AND organizer_id = $2`. Only when no row matches does a second query decide between `404` and `403`. A user asking about someone else's *ticket* gets `404`, so ticket IDs can't be probed.
- **Google accounts are matched by Google's ID, never by email.** The site doesn't verify the addresses people type, so an existing account with the same address might belong to someone else. Connecting Google to it takes its password, once. The sign-in uses the server-side flow with `state`, `nonce` and PKCE, all derived from one secret in an httpOnly cookie.
- **A new password ends every login.** Login and reset tokens are signed with keys derived from the server's secret and the account's password hash. Changing the password invalidates them all at once, which also makes a reset link work only once, with no table of tokens to keep. Reset links last an hour, and an account can be sent three an hour.
- **Changing capacity keeps sold seats sold.** An update moves `available_tickets` by the same amount as `total_capacity` changes. It is refused if the new capacity is below the number of seats already sold.
- **One set of rules for the API and the pages.** The pages and the API call the same `app` actions, so a rule changes in one place.
- **Pages work in the viewer's timezone.** Times are stored in UTC and rendered in UTC, and a few lines of script relabel them in the browser's timezone. The event form posts the browser's IANA zone alongside the `datetime-local` value, so "8 PM" means 8 PM where the organizer is.

- **Discovery never makes a visitor wait on another site.** Listings are read in the background, at most every 12 hours per city, and searches run against the database. The fetcher reads only the schema.org data in public listing pages, sends four spaced-out requests per city, and stops asking a source the first time it refuses. X and Instagram disallow automated access, so the page links to a search there instead.
- **Shared links can't be aimed at private systems.** A pasted link comes from a stranger, so the server reads only `https` pages on port 443, checks the resolved IP address at the moment of connecting (which also covers redirects and names that point inside), and refuses private and reserved ranges. Each member gets 20 page reads an hour and 10 listings a day, and pages on X, Instagram, Facebook, TikTok and LinkedIn are never read; the member types those details in.
- **Friends can't widen who sees what.** Queries about friends return only accepted friends who share their plans, and usernames, never emails. The Friends page lists public events only. An invitation to a private event carries the link it was sent with, so replacing that link withdraws it, and someone who holds a ticket but not the link can't pass the event on. A declined request looks the same to the sender as one still waiting.
- **Location stays private.** Coordinates are rounded to about 1 km in the browser, matched against a built-in list of places, and kept out of the logs, as are invite tokens.

### Data model

```mermaid
erDiagram
    users ||--o{ events : organizes
    users ||--o{ tickets : books
    events ||--o{ tickets : has
    artist ||--o{ events : performs
    users ||--o{ friendships : "asks or is asked"
    users ||--o{ event_invites : "sends or receives"
    events ||--o{ event_invites : has
    users {
        uuid id PK
        varchar username UK
        text email_address UK
        text password "bcrypt hash"
        varchar google_id UK "null without Google"
        boolean shares_attendance "friends see my events"
    }
    events {
        uuid id PK
        uuid organizer_id FK
        uuid artist_id FK
        varchar event_name
        varchar location
        timestamptz start_time
        int total_capacity
        int available_tickets
        int price_cents
        varchar category
        text description
        text image_url
    }
    tickets {
        uuid id PK
        uuid event_id FK
        uuid user_id FK
        int quantity "1 to 10"
        int total_cents
        varchar status "confirmed or cancelled"
    }
    friendships {
        uuid requester PK, FK
        uuid addressee PK, FK
        varchar status "pending, accepted or declined"
    }
    event_invites {
        uuid event_id PK, FK
        uuid sender PK, FK
        uuid recipient PK, FK
        text invite_token "a private event's link when sent"
        boolean dismissed
    }
    artist {
        uuid artist_id PK
        varchar name
        text_array members
        int external_id
    }
```

Schema changes are versioned migrations in [`database/`](database/), and each `up` has a matching `down`.

## API reference

All request and response bodies are JSON. Timestamps use RFC 3339, for example `2027-03-14T19:00:00Z`. Money is an integer number of cents.

**Authentication.** `POST /login` returns a token and also sets an `access` cookie (httpOnly, `SameSite=Lax`, valid for 12 hours). Browsers send the cookie automatically. Other clients send `Authorization: Bearer <token>`. Routes marked 🔒 return `401` without a valid token. When a browser navigates to a protected page without one, it is redirected to `/login` instead.

**Errors.** Client errors use this shape. `field` is present when one input caused the problem:

```json
{ "error": "Start time must be in the future.", "field": "date" }
```

| Status | Meaning |
|---|---|
| `400` | malformed JSON or bad query parameter |
| `401` | not logged in |
| `403` | logged in, but not the owner |
| `404` | no such resource (also returned for IDs that aren't UUIDs) |
| `409` | conflict: duplicate account, sold out, ticket already cancelled, capacity below seats sold |
| `422` | validation failed, or the event has already started |
| `500` | server error (plain-text body; details are only logged) |

### Endpoints

| Method | Path | Auth | Description | Success |
|---|---|---|---|---|
| `POST` | `/createUser` | | Register | `201` user |
| `POST` | `/login` | | Log in; sets the cookie | `200` `{ "token": "…" }` |
| `POST` | `/logout` | | Clear the cookie | `204` |
| `GET` | `/me` | 🔒 | Current user | `200` user |
| `DELETE` | `/me` | 🔒 | Delete my account and everything in it | `204` |
| `GET` | `/events` | | List or search events | `200` event[] |
| `GET` | `/events/{id}` | | One event | `200` event |
| `POST` | `/events` | 🔒 | Publish an event (caller becomes organizer) | `201` event |
| `PUT` | `/events/{id}` | 🔒 owner | Replace an event's editable fields | `200` event |
| `DELETE` | `/events/{id}` | 🔒 owner | Delete an event and its bookings | `204` |
| `GET` | `/me/events` | 🔒 | Events I organize | `200` event[] |
| `POST` | `/events/{id}/tickets` | 🔒 | Book seats | `201` ticket |
| `GET` | `/me/tickets` | 🔒 | My bookings, newest first (cancelled ones included) | `200` ticket[] |
| `DELETE` | `/tickets/{id}` | 🔒 | Cancel my booking and release its seats | `204` |

### Accounts

`POST /createUser`
```json
{ "userName": "ada", "emailAddress": "ada@example.com", "password": "correct-horse" }
```
- **Rules:** the username is 3–50 characters; the email must be valid (it's stored lowercase); the password is at least 10 characters and at most 72 bytes, and not mostly a common word, a run of keys, or the username or email address.
- **Errors:** `409` when the email or username is taken. `field` says which.

`POST /login` takes `emailAddress` and `password` (the email match ignores case). Wrong credentials return `401` with a message that doesn't say which field was wrong.

`DELETE /me` takes `{ "password": "…" }` and answers `401` if it is wrong. Members who only sign in with Google have no password, and send `{ "emailAddress": "…" }` instead. It deletes the account, its bookings (seats at upcoming events go back on sale), the events it organizes with their bookings, and its shared links and reports, in one transaction. Every token for the account stops working. The moderator's account returns `409`, because whoever registered that address next would become the moderator.

**User object:** `{ "id", "userName", "emailAddress", "timeStamp" }`. The password hash is never serialized.

### Events

`GET /events` query parameters (all optional):

| Param | Meaning |
|---|---|
| `eventName` | case-insensitive substring match |
| `location` | case-insensitive substring match |
| `category` | exact match, ignoring case: `Music`, `Gospel`, `Shows`, `Movies`, `Food`, `Tech`, `Business`, `Arts`, `Sports` |
| `page` | 1-based page number |
| `limit` | page size, 1–100 (default 20) |
| `upcoming` | `true` hides events that have already started |

Results are ordered by start time.

`POST /events` and `PUT /events/{id}` body:
```json
{
  "eventName": "Lagos Jazz Night",
  "location": "Eko Hotel, Lagos",
  "date": "2027-03-14T19:00:00Z",
  "totalCapacity": 300,
  "availableTickets": 300,
  "priceCents": 1500,
  "category": "Music",
  "ticketsTypes": "General Admission",
  "description": "An evening of live jazz.",
  "imageUrl": "https://example.com/poster.jpg"
}
```

| Field | Rules |
|---|---|
| `eventName`, `location` | required, at most 255 characters |
| `visibility` | `public` (default) or `private`. Left out of an update, it stays as it was. Add `?invite=<token>` to read or book a private event |
| `streamUrl` | optional http(s) link |
| `date` | required, must be in the future |
| `totalCapacity` | 1 – 1,000,000 |
| `availableTickets` | optional, 0 – `totalCapacity`, default `totalCapacity`. Only used on create: on update, availability follows capacity changes |
| `priceCents` | 0 – 10,000,000. `0` means free |
| `category` | one of the categories above, default `Music` |
| `ticketsTypes` | optional label. Defaults to `FREE`, or `General Admission` when the event has a price |
| `description` | at most 5,000 characters |
| `imageUrl` | optional `http(s)` URL |

**Event object:** the fields above plus `id`, `organizerId`, and `artistid` for imported events.

### Tickets

`POST /events/{id}/tickets`
```json
{ "quantity": 2 }
```
- **Success:** returns `201` with the ticket. `totalCents` is the event price × quantity.
- **Errors:** `409` (with `"field": "quantity"`) when not enough seats are left, `422` when the event has started, `404` when the event doesn't exist.

**Ticket object:**
```json
{
  "id": "…", "eventId": "…", "userId": "…",
  "quantity": 2, "totalCents": 3000, "status": "confirmed",
  "createdAt": "2027-01-02T10:00:00Z",
  "eventName": "Lagos Jazz Night", "eventDate": "2027-03-14T19:00:00Z", "location": "Eko Hotel, Lagos", "category": "Music"
}
```

`DELETE /tickets/{id}`:
- **Success:** sets `status` to `cancelled` and returns the seats to the event.
- **Errors:** `409` if the ticket is already cancelled, `422` if the event has started, `404` if the ticket isn't yours.

### Example session

```bash
API=http://localhost:4000
curl -s -c jar -X POST $API/createUser -d '{"userName":"ada","emailAddress":"ada@example.com","password":"correct-horse"}'
curl -s -c jar -X POST $API/login      -d '{"emailAddress":"ada@example.com","password":"correct-horse"}'
EVENT=$(curl -s -b jar -X POST $API/events \
  -d '{"eventName":"Jazz Night","location":"Lagos","date":"2027-03-14T19:00:00Z","totalCapacity":50,"priceCents":1500}' \
  | sed -E 's/.*"id":"([^"]+)".*/\1/')
curl -s -b jar -X POST $API/events/$EVENT/tickets -d '{"quantity":2}'
curl -s -b jar $API/me/tickets
```

### Web pages

| Route | Page |
|---|---|
| `GET /` | Landing page: search, a calendar strip of the next five weeks, and the events on it in date order |
| `GET /events` | Browse upcoming events: search, category filter, "Load more" paging. Requests that don't accept `text/html` get the JSON listing instead |
| `GET /dashboard` 🔒 | Same browse page for logged-in users |
| `GET /signup`, `GET /login` | Auth pages. Their forms post to `POST /signup` and `POST /login-form` via htmx. Signing up asks for the password twice and logs you in. `?next=` returns you to the page you came from |
| `GET`/`POST /forgot-password` | Ask for a password reset link by email. The answer never says whether the address has an account |
| `GET`/`POST /reset-password` | Choose a new password with a link from the email |
| `GET /auth/google`, `GET /auth/google/callback` | Go to Google to sign in, and come back |
| `GET`/`POST /auth/google/finish` | Choose a username, or connect Google to an existing account with its password |
| `GET /account` 🔒 | Your details, and deleting your account |
| `POST /account/delete` 🔒 | Delete your account after checking your password, then go to the landing page |
| `GET /events-partial` | htmx fragment that re-renders the event grid for search, filters and paging |
| `GET /event/{id}` | Event details with a booking panel (guest, buyer, organizer, sold-out and started states) |
| `POST /event/{id}/book` 🔒 | Book from the panel, then go to My Tickets |
| `GET`/`POST /event/new` 🔒 | Create an event, with field errors shown inline |
| `GET`/`POST /event/{id}/edit` 🔒 | Edit your event (404 for anyone else) |
| `POST /event/{id}/delete` 🔒 | Delete your event after a confirmation |
| `GET /terms`, `GET /privacy` | Terms of service and privacy policy |
| `GET /discover` | Events near a place: `place` or `lat`+`lng`, `km`, `q`, `category`, `price`, `when` |
| `GET`/`POST /discover/add` 🔒 | Add a link to an event on another site, and see the ones you've added |
| `POST /discover/add/details` 🔒 | htmx fragment: the details form, filled in from the linked page |
| `POST /discover/add/remove` 🔒 | Remove a link you added |
| `GET`/`POST /discover/report` 🔒 | Report a link a member shared |
| `GET /admin/links` 🔒 moderator | Every shared link, most reported first (404 for anyone else) |
| `POST /admin/links/keep`, `POST /admin/links/remove` 🔒 moderator | Clear a link's reports, or take it down for good |
| `POST /event/{id}/invite/reset` 🔒 | Replace a private event's invite link |
| `POST /event/{id}/invite` 🔒 | Invite a friend to an event you can open |
| `GET /friends` 🔒 | Invitations, friend requests, where your friends are going, and your friends. `?add=<username>` fills in the add box |
| `POST /friends/add`, `/friends/accept`, `/friends/decline`, `/friends/remove` 🔒 | Ask someone, answer a request, or end a friendship |
| `POST /friends/dismiss`, `/friends/sharing` 🔒 | Hide an invitation, or choose whether friends see where you are going |
| `GET /my/events` 🔒 | Events you organize, with tickets sold |
| `GET /my/tickets` 🔒 | Your bookings |
| `POST /tickets/{id}/cancel` 🔒 | Cancel a booking in place |

Unknown routes get a 404 page in the browser and a JSON 404 for API clients.

## Testing

```bash
go test ./...                                   # unit tests, no database needed

docker compose up -d postgres-db                # integration tests against real Postgres
TEST_DATABASE_URL='postgres://ola:jesuYiwola@localhost:5433/theticketing?sslmode=disable' \
  go test -race -p 1 ./...
```

- **Unit tests** cover:
  - input validation
  - JWT handling: expired tokens, wrong key, wrong algorithm, `alg: none`
  - panic recovery
  - the seed fetcher, against a fake HTTP server, including a check that it never hangs
  - requests that must be rejected before they reach the database
  - every page and htmx fragment rendering, price parsing, timezone handling and `?next=` redirect safety
- **Integration tests** cover:
  - store queries and ownership rules
  - concurrent booking (20 buyers, 10 seats: exactly 10 succeed)
  - cancellation and refunded seats
  - a full HTTP session: sign up → log in → create → book → cancel → log out
  - an idempotency check for the seeder

  They run only when `TEST_DATABASE_URL` is set, and clean up the rows they create.

CI ([`.github/workflows/go.yml`](.github/workflows/go.yml)) runs build, `go vet` and the full suite with `-race` against a Postgres service container on every push and pull request to `main`.

## Project structure

```
cmd/                  server entry point (main.go) and seed command (seed/)
render.yaml           Render Blueprint: web service and Postgres
internal/server/      puts the site together and runs it
internal/web/         routes, middleware, pages and the JSON API, with no rules or queries
internal/accounts/    sign-up, login and the moderator, in three layers:
  domain/             the rules, with no web or database code
  app/                what people can do: sign up, log in, stay logged in, delete their account
  postgres/           stores accounts in PostgreSQL
internal/ticketing/   events, seats, bookings and private invites, in the same three layers
internal/discovery/   events on other sites, places, shared links and reports, in the same layers, plus:
  sites/              the only code that contacts other websites
internal/database/    connects to PostgreSQL and applies the migrations
internal/email/       sends email through Brevo's HTTP API
internal/seed/        the demo events, and the import of the artist dataset
database/             versioned SQL migrations (golang-migrate)
web/                  template cache, page and partial templates, static assets
docs/diagrams/        design sketches (draw.io)
```

The code follows domain-driven design: accounts, ticketing and discovery each keep their rules in `domain`, their actions in `app` and their queries in `postgres`. `internal/layers_test.go` fails if a `domain` or `app` package imports web or database code, or if `internal/web` reaches for the database itself.

## Roadmap

- **Payments:** bookings record a price but are reservations only. No payment provider is integrated.
- **Accounts:** email verification.
- **Tokens:** server-side token revocation. Logout clears the cookie, but a copied JWT stays valid until it expires or the password changes.

## License

[MIT](LICENSE) © 2026 Olayiwola Salawu
