# TechShop: the decisions so far, and why

A plain-language guide to how TechShop is built and why each choice won over the alternatives. It covers October to December 2026, up to M6 slice 5.

**Sources:**
- This page summarises; it does not replace the records.
- Every decision is logged, dated, in [`plan.md`](plan.md), and what was done and tested is in [`log.md`](log.md).
- Cross-plan choices are numbered in [`architecture-decisions.md`](architecture-decisions.md) (#1–#30).
- Where this page and those records disagree, the records win.

**Who decided**, marked on every decision:

| Mark | Meaning |
|---|---|
| **Owner** | You decided it, or asked for it directly |
| **Owner-approved** | Claude proposed it and you approved it |
| **Plan** | Written into the plan docs and built on. You have not explicitly confirmed it. |
| **Researched** | You asked for undecided rules to be researched and decided. The sources are in `plan.md`. |

---

## 1. Overall shape

### 1.1 Modular monolith, not microservices (Plan)

**Decision:**
- One Go backend: one codebase and one main PostgreSQL database.
- Split inside into modules: identity, catalogue, sales, payments, ledger, logistics, b2b and so on.
- Built into separate programs from the same code: `api`, `worker`, `migrate`, `seed`.

**Alternatives:**
- Microservices: one service and one database per domain.
- A single unstructured app.

**Why:**
- **Money and stock need real transactions.** Paying an order, reserving stock, posting the ledger and issuing an invoice happen in one database transaction, so they all succeed or all fail. Spread across services, every one of these flows would need sagas and compensating steps. That is where double charges and lost stock come from.
- **It suits a small team.** One deployment, one place to debug, and one test suite that runs the whole system.
- **The modules are kept separate.** They talk through narrow interfaces such as `PaymentPort`, `InvoicePort` and `DeliveryQuoter`, so any module can be moved into its own service later if it needs to scale alone. Notifications or search would be the likely first.

**It is still partly distributed:**
- the API and the worker are separate processes;
- the Python recommender is a real separate service with its own database;
- payment providers talk to us by webhook.

The usual distributed-system safeguards are in place: idempotency keys, deduplicated webhooks, the outbox pattern, timeouts, circuit breakers and fallbacks.

> **Open:** you haven't confirmed this. Confirm it, or choose the hybrid option (move out notifications and search, keep money, orders and stock together).

### 1.2 One monorepo with separate install roots (Owner-approved)

**Decision:**
- Layout: `frontend/` (5 Next.js web apps), `mobile/` (2 Expo apps), `backend/` (Go), `shared/` (code used by web and mobile), `infra/` (Docker, nginx), `recommendation/` (Python).
- `frontend/` and `mobile/` each have their own `node_modules`.
- No root `package.json`.

**Why separate install roots:**
- Expo pins a different React version from Next.js.
- One shared `node_modules` gave two copies of React, which breaks native builds.

**Why a monorepo:**
- One place for the API contract (`shared/api-client`) and the brand (`shared/design-tokens`).
- One change can update the backend and its screens together.

### 1.3 Five web apps, one staff portal (Owner)

**The apps:**
- `market`: the multi-vendor marketplace;
- `wholesale`: TechShop's own shop plus trade buying;
- `corporate`: the company site;
- `seller`: Seller Centre;
- `staff`: one portal for all staff modules, with sections by role.

**Why one staff portal:** one login, one deployment and shared code. A module can still be split out later. POS is the likely one, since it may need offline and hardware support.

---

## 2. Backend technology

| Decision | Chosen | Rejected | Why | Who |
|---|---|---|---|---|
| Language and router | **Go + Gin**, with **Huma v2** on top | — | You chose Go. Huma generates the OpenAPI spec from the code, so the docs and the typed TypeScript client can't drift from the API. | Owner (Go); Owner-approved (Huma) |
| Database access | **sqlc** (typed Go from SQL) + **goose** (SQL migrations) | Drizzle ORM in the frontend; an ORM in Go | Drizzle would have meant a second schema source and a Node dependency for migrations. sqlc checks queries against the schema when the code builds. | Owner-approved |
| Database | **PostgreSQL** | MySQL, MongoDB | Strict transactions, constraints, row-level security, full-text search, and queues built on the database | Owner |
| Background jobs | **River** (a job queue in Postgres) | Redis-based queues | A job is queued in the same transaction as the data it depends on, so a job is never lost or queued for a change that was rolled back | Owner-approved |
| Events | **Transactional outbox** (an event row written in the same transaction, then delivered) | Publishing directly to a queue | A direct publish beside a database write can do one without the other (the "dual write" problem). The outbox makes them atomic. | Plan |
| Unit of work (`uow.Tx`) | One transaction carries data changes, audit entries, events, messages and jobs | Each module doing its own | Everything a business action causes is saved together or not at all | Plan |
| Redis | **Not at launch (#12), then allowed (#30)**, for caches and counters only | Redis as a source of truth | Postgres stays the truth for money, orders, stock, sessions, audit and jobs. Redis may speed up hot paths later. | Owner (#30 supersedes #12) |
| Search | **Postgres** (full-text + trigram) behind a `search.Port` interface (#21) | Meilisearch or OpenSearch at launch | One fewer system to run. The interface means an engine can be swapped in when measurements say so. | Plan |
| Realtime | **Server-Sent Events** + Postgres `LISTEN/NOTIFY` (#4) | WebSockets | Data only flows server → client. SSE works through nginx without an extra gateway; riders send their location with plain POSTs. | Plan |
| PDFs | **maroto** | HTML-to-PDF with headless Chrome | Pure Go, no browser to run on the server. Approved with the M0 package list. | Owner-approved |
| Approved packages | Huma, River, golang-jwt, argon2id, TOTP, AWS S3 SDK, maroto | — | Every dependency needs your approval. None has been added since this list. | Owner |

### 2.1 Code layout: `internal/modules`, `internal/platform`, `pkg/` (Owner)

- **`internal/modules/<feature>/`**: business features, each split into routes, handlers, DTOs, service and tests.
- **`internal/platform/`**: TechShop's shared plumbing (config, auth, permissions, HTTP helpers, unit of work, outbox, jobs, idempotency, rate limits, realtime, storage).
- **`pkg/`**: generic code that could be reused in any project (money, validation, crypto, pagination, logging, the Postgres client).
- **Why:** you created `pkg/` and expected `internal/modules/`. The first build ignored both and was restructured on 2026-10-21 (moved, not rewritten; tests proved no change in behaviour).
- **Repository layer only where it earns its place:** no wrappers that just pass calls through to sqlc.

---

## 3. Data and the database

| Decision | Why | Who |
|---|---|---|
| **Only the Go backend touches the main database.** Web and mobile use the API through `@techshop/api-client`. | The API is the single gateway, so every rule, permission check and audit log is applied in one place | Owner |
| **Each service owns its database.** The recommender has a private Postgres; Go pulls its results through an API (#29). | No service depends on another's tables, and the shop keeps working if Python is down | Owner |
| **Least-privilege database users** (app, migrations, read-only) | A bug or breach in the app can't drop tables or bypass migrations | Plan (M4 slice 0) |
| **Row-level security** on seller tables (`sellers.*`, listings, fulfilments) | A second guard: even if an API check were missed, a seller's queries can't touch another shop's rows | Owner ("add RLS in M4") |
| **Money in kobo** (whole numbers) | Floating-point maths loses kobo. Integers are exact. | Plan |
| **Order subtotal stored without VAT** (#24) | Consumer prices include VAT, but the schema's total check needs subtotal + VAT = total. Screens show the VAT-inclusive amount. | Plan; **VAT treatment awaits finance** |
| **A double-entry ledger** with typed postings and a unique posting key | Every naira has a matching debit and credit, a retry never posts twice, and nightly checks catch differences | Plan |
| **Constraints in the database**, not only in code (for example: approver ≠ proposer, over-receipt ≤ 5 %, unique provider reference) | The database refuses bad data even if code is wrong | Plan |

---

## 4. Security and identity

| Decision | Alternatives | Why | Who |
|---|---|---|---|
| **Backend-for-frontend:** each Next.js app keeps tokens in its own encrypted `httpOnly` cookie, and the browser never calls the API (#13) | Tokens in browser storage | Scripts can't steal the tokens (XSS), the API has no cookies so it can't be targeted by CSRF, and web and mobile use the same API | Plan |
| **Passwords: argon2id**; staff, seller finance and business admins use an authenticator (TOTP) | bcrypt; SMS-only | The current recommended hashing method; SMS can be intercepted | Plan |
| **Step-up + dual control for sensitive actions** (#19): a fresh MFA within 10 minutes, and the approver must differ from the requester | Separate rules per module | One pattern for refunds, payouts, credit, adjustments, campaigns, KYC and purchase orders. Nobody can move money alone. | Plan |
| **Rate limits and risk counters in Postgres** (#17) | Redis | Consistent with "no Redis at launch" and works across API instances. Can move to Redis now that #30 allows it. | Plan |
| **Config refuses weak secrets** outside development | Warnings only | Production can't start with a default or example key | Owner (rule) |
| **Sensitive data:** KYC IDs and bank numbers encrypted, with a "blind index" (a keyed hash) for spotting duplicates; BVN/NIN for reserved accounts never stored | Storing them in plain text | NDPA data minimisation; a leak exposes nothing useful | Plan; Researched (BVN) |
| **24-hour payout hold** after any change to phone, email, password or bank details (#22) | — | Closes the most common way stolen seller accounts are robbed | Plan |
| **Rider device comes from the signed-in session**, not a request header (#28) | A device ID header | A header can be forged; the session can't | Plan |
| **Fraud: rules in Go at each checkpoint** (#20) | A Python ML model | Must run inside the request (30 ms budget) and fail safely. There's no fraud history to train a model at launch. | Plan |

---

## 5. Payments and money

| Decision | Why | Who |
|---|---|---|
| **Fake providers by default** in development, with a dev checkout page that sends real signed webhooks (#25) | No live keys or real calls during the build, yet the full webhook path is tested | Plan |
| **Paystack, Monnify (Moniepoint's gateway, stored as `moniepoint`), OPay** adapters built from public docs | Your three providers. Monnify and OPay are refused outside development until confirmed against their sandboxes. | Owner (providers); Researched (details) |
| **Webhooks only prompt a re-check:** the signature is checked on the raw body, the event is stored once, then the provider is asked for the truth | A forged or replayed webhook can't mark anything paid | Plan |
| **Idempotency keys** on checkout, order placement and invoice payment | A double click or network retry never charges twice | Plan |
| **Circuit breaker per provider** | A failing provider is skipped quickly instead of slowing checkout | Plan |
| **Every refund waits for a human approver**, including automatic ones | Dual control on money leaving the business | Plan |
| **Late payment:** restore the order if stock can be reserved again, otherwise refund | Not everyone pays within the window | Plan; **your decision #57 still open** |
| **Who funds a discount is derived from the promotion, not stored** (#23) | The database was frozen at the time. Sellers are still paid correctly. | Plan |
| **Seller payouts:** the amount comes from eligible delivered orders, capped by the ledger balance; Tuesday/Friday runs; dual approval; our payout ID is the transfer reference | Refunds are netted automatically, and a retry can never pay twice | Plan + Researched |

---

## 6. Orders, logistics and the marketplace

| Decision | Alternatives | Why | Who |
|---|---|---|---|
| **One fulfilment state machine** (`sales.Move`) used by every module | Each module changing statuses itself | Status changes are always valid and recorded | Plan |
| **Rider or courier decided at packing** (#27) | At checkout | Delivery zones can change between checkout and packing | Plan |
| **Delivery confirmed with a hashed 6-digit code**, photo as fallback | Rider taps "delivered" | Delivery releases sellers' money, so it must be proven | Plan |
| **Riders never see the customer's phone**; customers see the rider only while their own parcel is on its way | — | Privacy | Plan |
| **Sellers drop parcels at a TechShop hub within 24 hours of packing** | Rider pickup from sellers; sellers' own couriers | Jumia's model in Nigeria. TechShop controls delivery, which is what releases the seller's money. | Researched |
| **A price cut more than 40 % below other sellers sends a listing back to review** | Review at creation only | Stops "get approved, then bait the price" scams | Plan |
| **Unverified reviews count half** | Equal weight | Verified buyers are more trustworthy | Plan |
| **Change-of-mind returns within 7 days**, sealed, hygiene items excluded; delivery fee refunded only when it's our fault | No change-of-mind returns | Jumia practice. FCCPA s.122 only requires refunds for faulty goods, so this is goodwill. | Researched |

---

## 7. After-sales and risk (M5)

- **Risk outcomes:**
  - scores: allow below 40, step-up 40–69, hold 70–89, block 90 and above;
  - if the engine errors: allow below ₦200,000, hold above;
  - **why:** an engine error must fail safely without blocking every sale.
- **Held orders:** paid, but not released to picking until an analyst clears them.
- **Warranty:** TechShop handles every claim on items bought here, including sellers' and manufacturers' warranties. That is Nigerian retail practice, and the FCCPC holds marketplaces to it.
- **Trade-ins:**
  - online estimate, then in-store inspection; condition factors of 55, 45, 35 and 10 % of the new price;
  - accepted devices are refurbished before resale;
  - **why:** the model used by Airtel, Slot, Apple and Samsung.
- **Store credit** pays the whole order or isn't offered. Split payments would mean reworking refunds and expiry first.
- **Support:**
  - first reply within 24 hours (4 hours for urgent tickets);
  - auto-close 4 days after a ticket is resolved;
  - **why:** industry benchmarks and Zendesk's defaults.

---

## 8. B2B (M6, in progress)

- **Trade prices** are only for members of a verified business. Before M6, any wholesale visitor saw them.
- **Business roles:** admin, buyer (with an optional approval limit) and approver. Orders above a buyer's limit wait up to 24 hours for an approver, and nobody approves their own order.
- **Quotes:**
  - only TechShop's own listings can be quoted;
  - valid at most 30 days, because naira prices move;
  - public requests are allowed, with rate limits and a honeypot.
- **Credit:**
  - the business applies, an account manager proposes, finance approves; the database also refuses approver = proposer;
  - terms of 7, 14, 30, 60 or 90 days (net 30 default), from Nigerian supplier practice;
  - the limit is checked inside checkout with the credit row locked, so two orders can't both use the last of it.
- **Tax invoices:**
  - issued when the order is confirmed, not at dispatch;
  - **why:** VAT is due at supply or invoice, and the sale is already in the books then.
  - Issuer details are placeholders until you provide them.
  - NRS e-invoicing waits for TechShop's turnover band and a provider contract.
- **Dunning:**
  - reminders 3 days before the due date, on it, and 7 and 14 days after;
  - automatic credit hold at 30+ days overdue, which lifts itself once paid.
- **Paying invoices:**
  - card, one-time transfer, or a permanent Monnify account per business;
  - BVN/NIN is passed to Monnify and never stored;
  - deposits are matched by the invoice number in the narration, otherwise oldest invoice first; anything left over stays on account;
  - **open:** the webhook field shape must be confirmed in the Monnify sandbox.
- **Still to come:** credit notes, offline payments, purchasing, and the wholesale and staff screens.

---

## 9. Frontend (web)

| Decision | Alternatives | Why | Who |
|---|---|---|---|
| **Custom CSS on a design system** (CSS Modules + tokens), **no Tailwind** | Tailwind, component libraries | Your rule. Full control of the brand and smaller CSS. | Owner |
| **Design tokens in TypeScript** (`shared/design-tokens`), generating CSS for the web; mobile imports the values | Hand-written CSS variables | One brand definition for web and mobile. CI fails if the generated CSS is stale. | Owner-approved |
| **Visual direction:** neutral colours, one blue action colour, clear sale and promo colours, WCAG AA contrast | — | Researched from Apple, Samsung, MSI, Amazon, Jumia and Gucci (principles only, nothing copied) | Researched |
| **Generated types, hand-written API client** (~150 lines) | `openapi-fetch` | `shared/` sits outside both install roots, so a runtime dependency there wouldn't resolve. Types-only adds no shipped code. | Plan |
| **Pages grouped by feature** (`features/<name>/` with loaders, actions, components) | Grouped by file type | Your rule: group by feature, with shared pieces in one place | Owner |
| **Seller and staff apps are not indexed** by search engines | — | Internal tools must not appear in search results | Plan |
| **Screens built ahead of their API use labelled sample data** | Waiting for the backend | Lets each screen be designed and checked early. Each is switched to the real API when its milestone lands. | Plan |

---

## 10. Mobile

| Decision | Alternatives | Why | Who |
|---|---|---|---|
| **Expo (React Native) with expo-router**, two apps: customer and logistics (delivery + dispatch in one, by role) | Native apps; Flutter | One language with the web; one app per audience | Owner-approved |
| **Payments through the system browser** (`expo-web-browser`), verified on the server (#14) | WebView; provider SDKs | Keeps 3-D Secure, bank-app and USSD hand-offs working; no card data in the app | Plan |
| **Rider app works offline**: actions are queued and sent in one batch, each applied once | Online only | Riders lose signal. One rejected action never blocks the rest. | Plan |
| **Expo patch versions kept to what `expo-doctor` expects**, with known advisories accepted until SDK 58 | Forcing newer sub-packages | Forcing ES-module-only packages into expo-router 57 would most likely break routing | Owner (2026-12-07) |
| **No B2B screens on mobile** | — | B2B is web-only in the mobile plan | Plan |

---

## 11. Recommendations

- **One combined system** (#11):
  - simple rules in Go from day one;
  - a nightly Python job;
  - Go re-ranks within each session;
  - an optional live Python service later.
- **Each model must beat plain popularity** in offline tests before it gets any weight, so adding a model can't make launch-day shelves worse.
- **Go has the last word:** in stock, accessories that fit, never cars among gadgets, fair exposure for sellers.
- **Fallbacks:** shelves fall back to rules if results are more than 72 hours old, and are never empty.
- **Privacy:**
  - personal shelves only with consent;
  - pseudonymised data only;
  - Python has its own database (Owner, #29).
- **Status:** design and Python scaffold only. The Go side is M7.
- **Known gap:** `recommendations.md` §4.2 still describes Python pushing results to Go. Your later decision is that Go pulls them. The doc needs correcting before M7.

---

## 12. How the work is done

| Rule | Why | Who |
|---|---|---|
| Every plan and decision logged, dated and append-only (`plan.md`); actions and checks in `log.md` | A permanent, auditable record | Owner |
| Build in slices; each slice is unit-tested, e2e-tested against a real local stack, then committed | An API isn't done until it has been called and checked | Owner |
| One branch per milestone; a new branch after a merge; push finished branches; **you open PRs**; never push to `main` | `main` stays reviewable | Owner |
| **No Claude co-author lines** in commits | Your preference | Owner |
| Ask before adding dependencies, deleting things, or changing code on Claude's own opinion | You stay in control of risk and cost | Owner |
| Undecided business rules: research, pick the best option, log the sources | Keeps work moving without guessing | Owner |
| CI checks code only; deployment goes in its own workflow; `make check` runs what CI runs | Checking is kept separate from releasing | Owner |
| Be critical: challenge ideas, including yours, give trade-offs, then recommend | Better decisions | Owner |

---

## 13. Mistakes made, and how they were corrected

These are recorded so they aren't repeated.

1. **Drizzle was put in the frontend with database access** (2026-10-01). It conflicted with "only the API touches the database" and should have been raised first. Replaced by goose + sqlc in Go.
2. **The backend ignored your `pkg/` and `internal/modules/` folders** in the first build. It was restructured on 2026-10-21 by moving code, not rewriting it, with tests proving the same behaviour.
3. **Phone-code sign-in skipped the authenticator** for accounts that had one. Found and fixed in M4.
4. **Migration 00038 dropped the `trade_in` journal type** (copied from the wrong line). The e2e tests caught it before commit.
5. **The Expo fix went on a separate branch** when you wanted it in M6. It was cherry-picked into M6, and the extra PR was closed.
6. **The monolith-vs-microservices choice was never confirmed with you** before building. See §1.1.

---

## 14. Decisions still waiting for you

| # | Decision | Recommended |
|---|---|---|
| 1 | Monolith vs hybrid vs microservices (§1.1) | Keep the modular monolith |
| 2 | Guest checkout on the web (#15) | Phone code at checkout |
| 3 | VAT treatment and rate | Confirm with your accountant |
| 4 | Late-payment policy (#57) | Restore the order or refund (current setting) |
| 5 | TechShop's invoice details (name, address, TIN, CAC number) | Needed before go-live |
| 6 | NRS e-invoicing: turnover band and access-point provider | Needed for your band's go-live date |
| 7 | Couriers for areas outside delivery zones | — |
| 8 | Staff role list (which roles see which modules) | Current dev roles as a starting point |
| 9 | Recommender: consent basis, how long data is kept, who maintains accessory compatibility, where the nightly job is hosted | See `recommendations.md` §13 |
| 10 | Live payment keys and sandbox checks for Paystack, Monnify and OPay | Before go-live |
| 11 | Hosting, deployment and the secrets manager | Infisical or Doppler, or your cloud's own manager |
| 12 | Mobile bundle IDs (`com.techshop.*`) | Confirm before the first store submission; they can't change afterwards |
