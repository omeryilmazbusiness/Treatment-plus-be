# treatment-plus-be

Tedavi Planı Platformu API. Go modular monolith, hexagonal (ports & adapters), SOLID.

Kimlik: user + rol (`clinic` | `personal`). Register / login / refresh / logout / me. Cookie yok.

## Çalıştırma

```bash
cp .env.example .env
make up
```

- API: `http://localhost:8080/healthz` (proses)
- Hazır: `http://localhost:8080/readyz` (Postgres)
- Auth: `POST /v1/auth/register` (`role`: clinic|personal), login/refresh/logout, `GET /v1/auth/me`
- Local compose: Postgres `localhost:5434` (5432 çakışmasın diye)

Ayrı komutlar:

```bash
make docker-up      # Postgres 16
make migrate-up     # golang-migrate
make run            # cmd/api
make worker         # cmd/worker (Faz 0 boş kuyruk)
make test           # unit + arch-lint
```

## Süreçler

| Process | Görev |
|---|---|
| `cmd/api` | Senkron komut / sorgu |
| `cmd/worker` | PDF, AI, e-posta, outbox (Faz 7+) |
| `cmd/migrate` | Şema (advisory lock) |

Tarayıcı bu API’ye cookie atmaz. Cookie Next BFF’de kalır (`treatment-plus-fe`).

## Mimari

Bağımlılık tek yön: `domain ← app ← adapters`. Adapter başka adapter import etmez.

```
cmd/            composition root (sinyal, dinleme)
internal/
  bootstrap/    wiring — yalnızca cmd import eder
  shared/       id, money, clock, errx, ctxkey
  platform/     httpx, postgres, redis, rls, otel, authn, authz, outbox
  identity/     domain app http pg mem
  clinic/       …
  catalog/
  plan/
  media/
  output/
  share/
  ai/
  arch/         import kuralı testi
```

Sekiz bounded context. Domain paketi `net/http`, `pgx` veya vendor SDK görmez. CI `go test ./internal/arch` ile kırılırsa build düşer.

## Env

Zorunlu: `DATABASE_URL` (production'da ayrıca `JWT_ACCESS_SECRET`, `KMS_KEY`, `APP_URL`, `CORS_ORIGINS`).

Medya & PDF / Railway Bucket: `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY` (opsiyonel `S3_PATH_STYLE=false`). Railway'in otomatik inject ettiği `ENDPOINT`, `REGION`, `BUCKET`, `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY` değişkenleri de doğrudan desteklenir. Boş bırakılırsa local'de in-memory storage kullanılır.

Sırlar image’a gömülmez; Railway variables.

## Railway

EU, private network. Servisler: `api`, `worker`, Postgres, Storage Bucket.

- API: `railway.toml` — pre-deploy migrate, health `/healthz`
- Worker: `railway.worker.toml`

## Sıra (bozulmaz)

0 iskelet → 1 kimlik + RLS → 2 marka → 3 katalog → 4 plan → 5–6 hasta web + link → 7 medya/PDF → 8 AI

Classic PDF: `POST /v1/plans/:id/pdf` (ready plan), `GET` ile indir. Award görseli statik; logo/kapak/hekim/röntgen/lab/otel `POST /v1/media`.

## Admin paneli API

Ayn� giri� (POST /v1/auth/login) kullan�l�r; hesab�n rol� dmin ise /v1/admin/* a��l�r. Ana admin, ilk a��l��ta ADMIN_EMAIL + ADMIN_PASSWORD (>=8 karakter) ile olu�turulur; ba�ka admin yaln�zca ana admin taraf�ndan (POST /v1/admin/admins) eklenir. Kay�t ekran�ndan dmin rol� se�ilemez.

| Endpoint | Ama� |
|---|---|
| GET /admin/overview | toplam kullan�c�, belge, paket da��l�m� |
| GET /admin/users?q&role&plan_id&subscription_status&account&sort&order&limit&offset | kullan�c� listesi (paket, hak, kullan�m, belge say�s�) |
| GET /admin/users/{id} | detay + ileti�im + son belgeler |
| PUT /admin/users/{id}/subscription | paket ata / hak ekle (add_credits, bonus_plan_quota, plans_created_count, status, period_end, reset_usage) |
| PATCH /admin/users/{id}/status | hesab� ask�ya al / a� ({disabled}) |
| POST /admin/users/{id}/reset-password | �ifre s�f�rla |
| GET /admin/documents | t�m belgeler (user_id, status, kind, q) |
| GET/POST/PATCH /admin/plans | paket katalo�u (pasifler dahil) |
| GET/PUT /admin/settings/free-trial | ilk kay�t �cretsiz hak say�s� ({credits}) |
| POST /admin/admins | yeni admin (yaln�z ana admin) |
| GET /admin/audit-log | admin i�lem kayd� |
