# back_end_core

**Template back-end Go** để khởi tạo nhanh các project mới. Tổ chức theo kiểu **modular monolith**: một server duy nhất, code chia theo từng tính năng (module). Server cung cấp REST API (`/api/v1/...`) cho n8n, frontend và các hệ thống khác.

Template đã có sẵn phần hạ tầng mà project nào cũng cần: config, log, kết nối PostgreSQL, migration, response và lỗi thống nhất, middleware bảo vệ, tắt server an toàn, Docker, CI. Project mới chỉ việc viết module nghiệp vụ.

---

## Mục lục

1. [Tạo project mới từ template](#1-tạo-project-mới-từ-template)
2. [Yêu cầu](#2-yêu-cầu)
3. [Chạy nhanh](#3-chạy-nhanh)
4. [Cấu hình (.env)](#4-cấu-hình-env)
5. [Cấu trúc thư mục](#5-cấu-trúc-thư-mục)
6. [Kiến trúc](#6-kiến-trúc)
7. [Cấu trúc một module](#7-cấu-trúc-một-module)
8. [Quy ước API](#8-quy-ước-api)
9. [Middleware](#9-middleware)
10. [Logging](#10-logging)
11. [Database và migrations](#11-database-và-migrations)
12. [Lệnh thường dùng](#12-lệnh-thường-dùng)
13. [Build và triển khai](#13-build-và-triển-khai)
14. [Quy tắc viết code](#14-quy-tắc-viết-code)
15. [Xử lý sự cố](#15-xử-lý-sự-cố)

---

## 1. Tạo project mới từ template

Mọi import trong code đều bắt đầu bằng module path `github.com/Thanh-Tai-1510/back_end_core`. Công cụ `gonew` của Go tạo một bản copy và **đổi toàn bộ module path** trong một lệnh:

```powershell
go run golang.org/x/tools/cmd/gonew@latest github.com/Thanh-Tai-1510/back_end_core github.com/<owner>/<ten_project>
cd <ten_project>
```

Sau đó:

1. `copy .env.example .env` rồi điền giá trị thật.
2. Xóa module không cần. Ví dụ không cần `setting`: xóa thư mục `internal/modules/setting/`, file `migrations/0001_create_settings.*.sql` và dòng `setting.New(deps)` trong `cmd/api/main.go`.
3. Sửa `@title` / `@description` ở đầu `cmd/api/main.go`, rồi chạy `task swag`.
4. `git init` và commit lần đầu.

> `gonew` lấy code từ GitHub, nên template phải được push lên trước.

---

## 2. Yêu cầu

| Phần mềm | Phiên bản | Bắt buộc | Cài đặt |
| --- | --- | --- | --- |
| Go | 1.27.4+ | Có | <https://go.dev/dl> |
| PostgreSQL | 14+ | Có (hoặc dùng Docker) | |
| Task | v3 | Nên có | `go install github.com/go-task/task/v3/cmd/task@latest` |
| migrate CLI | v4 | Có | `go install -tags "postgres" github.com/golang-migrate/migrate/v4/cmd/migrate@latest` |
| swag | v1.16+ | Khi sửa API | `go install github.com/swaggo/swag/cmd/swag@latest` |
| Docker | bất kỳ | Không | Chạy cả stack bằng một lệnh |
| golangci-lint | v2 | Có (cho `task check`) | `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest` |
| govulncheck | mới nhất | Có (cho `task check`) | `go install golang.org/x/vuln/cmd/govulncheck@latest` |

Các công cụ cài bằng `go install` nằm trong `%USERPROFILE%\go\bin`. Thư mục này phải có trong `PATH`.

---

## 3. Chạy nhanh

### Cách A: Docker (không cần cài PostgreSQL)

```powershell
task docker:up        # hoặc: docker compose -f docker/docker-compose.yml up --build
```

Lệnh này dựng PostgreSQL, chạy migration rồi khởi động API ở <http://localhost:8765>. PostgreSQL của Docker mở ở cổng **5433** trên máy, để không đụng PostgreSQL có sẵn. Cả hai cổng chỉ mở ở `127.0.0.1`: máy khác trong mạng LAN không truy cập được.

### Cách B: Chạy trực tiếp với PostgreSQL có sẵn

```powershell
copy .env.example .env    # rồi điền PG_* thật
task migrate:up           # tạo bảng
task run                  # hoặc: go run ./cmd/api
```

### Kiểm tra

```powershell
curl.exe http://localhost:8765/api/v1/health          # {"data":{"status":"ok"}}
curl.exe http://localhost:8765/api/v1/health/ready    # {"data":{"status":"ready"}} nếu DB kết nối được
```

Swagger UI (chỉ khi `APP_ENV=dev`): <http://localhost:8765/swagger/index.html>

Trong PowerShell phải gõ `curl.exe`, vì `curl` là alias của `Invoke-WebRequest`. Tắt server: `Ctrl + C`. Server sẽ chờ các request đang chạy xong rồi mới tắt.

> Luôn chạy lệnh từ **thư mục gốc repo**: file `.env` được tìm trong thư mục hiện tại của terminal.

---

## 4. Cấu hình (.env)

Toàn bộ cấu hình đọc từ **biến môi trường**, một lần lúc khởi động (`internal/platform/config`). Khi dev, biến được nạp từ file `.env`. Trên server thật thì set trực tiếp qua Docker, systemd hoặc hosting. Biến môi trường có sẵn **luôn thắng** giá trị trong `.env`.

| Biến | Bắt buộc | Mặc định | Ý nghĩa |
| --- | --- | --- | --- |
| `APP_ENV` | Không | `dev` | `dev` hoặc `prod`. `prod` thì log JSON, Gin release mode, tắt Swagger, bật HSTS. Giá trị khác thì server **dừng ngay**. |
| `HTTP_PORT` | Không | `8765` | Cổng server lắng nghe. |
| `CORS_ALLOWED_ORIGINS` | Không | rỗng | Origin của trình duyệt được gọi API, cách nhau bằng dấu phẩy. Rỗng = tắt CORS. `*` = mọi origin, **chỉ dùng khi dev**: prod gặp `*` thì server **dừng ngay**. |
| `TRUSTED_PROXIES` | Không | rỗng | IP/CIDR của nginx hay load balancer được tin header `X-Forwarded-For`. Rỗng = không tin ai. |
| `PG_USER` | **Có** | | User PostgreSQL. |
| `PG_PASSWORD` | Không | rỗng | Mật khẩu PostgreSQL. |
| `PG_HOST` | **Có** | | Địa chỉ PostgreSQL. |
| `PG_PORT` | Không | `5432` | Cổng PostgreSQL. |
| `PG_DATABASE` | **Có** | | Tên database. |
| `PG_SCHEMA` | Không | `public` | Schema mặc định (`search_path`). Schema phải có sẵn trước khi chạy migration. |
| `PG_SSLMODE` | Không | `prefer` | `disable`, `require`, `verify-ca`, `verify-full`… DB nằm trên mạng thì dùng `require` trở lên. **Prod từ chối `disable`/`allow`/`prefer`**: server dừng ngay lúc khởi động. |
| `PG_MAX_CONNS` | Không | `10` | Số kết nối tối đa của pool cho **một** instance (1–1000). (số instance × giá trị) phải nhỏ hơn `max_connections` của PostgreSQL (mặc định 100). |

Thiếu biến bắt buộc, hoặc giá trị sai định dạng, thì server **dừng ngay lúc khởi động**. Lỗi cấu hình lộ ra sớm thay vì đến lúc có request mới hỏng.

### Config hay settings?

| | Config (biến môi trường) | Settings (bảng `settings`) |
| --- | --- | --- |
| Đọc khi nào | Một lần lúc khởi động | Lúc runtime |
| Muốn đổi | Sửa env và **restart** | Gọi API, **có hiệu lực ngay** |
| Chứa gì | Hạ tầng, **bí mật** (mật khẩu, khóa) | Giá trị nghiệp vụ admin cần chỉnh |

Bí mật **không bao giờ** lưu trong bảng `settings`: API đọc và trả bảng này ra ngoài.

### Quy tắc

- **Không commit `.env`.** Có commit `.env.example`, chỉ chứa giá trị mẫu.
- Thêm biến mới thì cập nhật **ba chỗ**: `config.go`, `.env.example`, bảng ở trên.
- Biến có mặc định hợp lý thì đọc bằng `getEnv(key, fallback)`. Biến bắt buộc thì đọc `os.Getenv(key)` rồi kiểm tra rỗng, **không** đặt fallback.

---

## 5. Cấu trúc thư mục

```
back_end_core/
├── cmd/api/main.go                 # Điểm khởi chạy: config → logger → DB → LẮP MODULE → chạy, tắt an toàn
├── migrations/                     # File SQL đánh số, chạy theo thứ tự (golang-migrate)
│   ├── 0001_create_settings.up.sql
│   └── 0001_create_settings.down.sql
├── internal/
│   ├── platform/                   # HẠ TẦNG dùng chung — KHÔNG import modules
│   │   ├── deps.go                 # struct Deps {Config, Log, DB} truyền cho module
│   │   ├── config/                 # Đọc + kiểm tra biến môi trường
│   │   ├── logger/                 # *slog.Logger (text khi dev, JSON khi prod)
│   │   ├── apperror/               # Kiểu lỗi chung: Status + Code + Message
│   │   ├── database/               # pgxpool, interface DBTX, WithTx
│   │   ├── httpx/                  # Response thống nhất, bind + validate, phân trang
│   │   ├── middleware/             # requestid, logger, recover, security, cors, bodylimit
│   │   └── server/                 # Gin, interface Module, /api/v1, timeout
│   └── modules/                    # NGHIỆP VỤ — mỗi module là một package
│       ├── health/                 # /health (sống) và /health/ready (sẵn sàng)
│       └── setting/                # Module MẪU: CRUD key/value đầy đủ các tầng
├── docs/                           # Swagger sinh tự động bởi `task swag` — không sửa tay
├── .github/workflows/ci.yml        # CI: gofmt, vet, build, test -race, govulncheck, golangci-lint
├── docker/                         # Mọi thứ Docker; build context luôn là gốc repo
│   ├── Dockerfile                  # Build 2 tầng → image distroless chỉ chứa binary
│   ├── Dockerfile.dockerignore     # Loại .env, .git… khỏi build — phải nằm cạnh Dockerfile
│   └── docker-compose.yml          # PostgreSQL + migrate + API cho dev, chỉ mở ở 127.0.0.1
├── Taskfile.yml                    # Lệnh tắt: task run, task check, task migrate:up…
├── .golangci.yml                   # Cấu hình linter
├── .env.example                    # Cấu hình mẫu — có commit
└── go.mod / go.sum                 # Thư viện — có commit
```

- **`internal/`**: Go **cấm** repo khác import code trong thư mục này.
- **`platform/`** không chứa nghiệp vụ, module nào cũng dùng được.
- **`modules/`** chia theo **tính năng**, không chia theo tầng (`controllers/`, `services/`). Thêm hay xóa một tính năng chỉ đụng đến một thư mục.

---

## 6. Kiến trúc

### 6.1 Chiều phụ thuộc

```
cmd/api  ──▶  modules/*  ──▶  platform/*
```

- `cmd/api` biết tất cả, và là nơi **duy nhất** lắp ráp mọi thứ.
- `platform/*` **không bao giờ** import `modules/*`.
- Module **không import** module khác, và **không đọc bảng** của module khác.

### 6.2 Server không biết module cụ thể

```go
type Module interface {
 RegisterRoutes(r *gin.RouterGroup)
}
```

Module được lắp trong `main.go`:

```go
deps := platform.Deps{Config: cfg, Log: l, DB: pool}

srv := server.New(cfg, l,
 health.New(pool),
 setting.New(deps),
)
```

Thêm module = thêm một dòng ở đây.

### 6.3 Luồng khởi động và tắt

```
main()
 ├─ config.Load()          lỗi → in ra stderr, exit 1
 ├─ logger.New()
 └─ run()
     ├─ bắt tín hiệu Ctrl+C / SIGTERM
     ├─ database.Connect() mở pool + ping (DB lỗi → dừng ngay)
     ├─ server.New(...)    middleware + module
     ├─ ListenAndServe     chạy trong goroutine
     └─ chờ: server lỗi  HOẶC  có tín hiệu tắt
           → srv.Shutdown(15s): ngừng nhận request mới, chờ request đang chạy xong
           → pool.Close()
```

### 6.4 Luồng một request

```
Client  GET /api/v1/settings/site_name
  ▼
RequestID → Logger → Recover → SecurityHeaders → CORS → BodyLimit
  ▼
handler.go      bind + validate                    ← chỉ tầng này biết Gin
  ▼
service.go      nghiệp vụ, transaction, entity→DTO  ← context.Context + struct thường
  ▼
repository.go   SQL                                 ← context.Context + DBTX
  ▼
PostgreSQL
```

Lỗi đi ngược lên:

```
repository   pgx.ErrNoRows → errNotFound            (không biết HTTP)
service      errNotFound   → apperror.NotFound(...)  (quyết định mã lỗi)
handler      httpx.Error(c, err)
httpx        ghi JSON + c.Error(err) → Logger ghi lỗi thật vào log
Client       404 {"error":{"code":"NOT_FOUND","message":"setting not found"}}
```

---

## 7. Cấu trúc một module

`internal/modules/setting/` là **module mẫu**. Module mới làm theo đúng cấu trúc này:

```
internal/modules/<tên>/
├── routes.go       # Module, New(deps), RegisterRoutes: khai báo URL, lắp các tầng
├── handler.go      # HTTP: bind → gọi service → httpx.OK/Created/Error
├── service.go      # Nghiệp vụ + transaction + map entity → DTO. KHÔNG import Gin
├── repository.go   # SQL. Trả lỗi sentinel (errNotFound…), KHÔNG biết HTTP
├── model.go        # ENTITY: map với bảng DB
└── dto.go          # Request/response: CONTRACT của API
```

Không tách thành thư mục con kiểu `setting/handler/`: tạo nhiều package nhỏ, dễ import vòng.

### Thêm một module mới

1. `task migrate:create -- create_<bảng>` → viết SQL `up` và `down` → `task migrate:up`.
2. Tạo `internal/modules/<tên>/`, viết lần lượt `model.go` → `repository.go` → `service.go` → `dto.go` → `handler.go` → `routes.go`. Copy từ `setting` rồi sửa là nhanh nhất.
3. Thêm một dòng `<tên>.New(deps)` vào `server.New(...)` trong `main.go`.
4. Viết annotation Swagger cho handler, rồi `task swag`.
5. `task check`.

### Module cần cấu hình

- **Giá trị cố định khi deploy** (thời hạn token, secret): module khai báo struct `Options`, `main.go` đọc từ config rồi truyền vào `New(deps, opts)`. Module không biết giá trị đến từ đâu.
- **Giá trị cần đổi lúc runtime:** module tự khai báo interface nhỏ (ví dụ `Int(ctx, key, fallback) int`), `main.go` truyền implementation của module `setting` vào. Tên key có tiền tố theo module (`auth.max_login_attempts`) và luôn có `fallback` trong code.

### Khi module cần dùng chức năng của module khác

Không import thẳng. Module **tự khai báo interface** thứ mình cần, rồi `main.go` truyền implementation vào:

```go
// trong package menu
type permissionChecker interface {
 Can(ctx context.Context, userID int64, perm string) bool
}
```

---

## 8. Quy ước API

### 8.1 Đường dẫn

- Mọi API nằm dưới **`/api/v1`**. Mỗi module có tiền tố riêng: `/api/v1/settings`…
- Thay đổi làm hỏng tương thích (đổi dạng response, đổi tên trường) thì tạo `/api/v2`, **không sửa** `/v1` mà client đang gọi.

### 8.2 Dạng response

```json
{ "data": { ... } }
{ "error": { "code": "NOT_FOUND", "message": "setting not found" } }
```

Mọi response đều theo dạng này, **kể cả 404 sai đường dẫn, 405 sai method, 413 body quá lớn và panic**.

API danh sách luôn trả:

```json
{ "data": { "items": [ ... ], "page": 1, "page_size": 20, "total": 57 } }
```

Tham số `?page=` (mặc định 1, tối đa 10.000) và `?page_size=` (mặc định 20, tối đa 100). Trang quá sâu làm PostgreSQL phải đọc rồi bỏ qua rất nhiều dòng; bảng lớn nên dùng phân trang keyset. `items` luôn là mảng, **không bao giờ** `null`.

### 8.3 Mã lỗi (`internal/platform/apperror`)

| Hàm | HTTP | `code` | Dùng khi |
| --- | --- | --- | --- |
| `BadRequest` | 400 | `BAD_REQUEST` | Dữ liệu sai hoặc thiếu |
| `Unauthorized` | 401 | `UNAUTHORIZED` | Chưa đăng nhập, token sai/hết hạn |
| `Forbidden` | 403 | `FORBIDDEN` | Không có quyền |
| `NotFound` | 404 | `NOT_FOUND` | Không tìm thấy |
| `MethodNotAllowed` | 405 | `METHOD_NOT_ALLOWED` | Sai method |
| `Conflict` | 409 | `CONFLICT` | Trùng dữ liệu |
| `PayloadTooLarge` | 413 | `PAYLOAD_TOO_LARGE` | Body vượt 1 MiB |
| `Internal` | 500 | `INTERNAL` | Lỗi hệ thống |
| `ServiceUnavailable` | 503 | `SERVICE_UNAVAILABLE` | Phụ thuộc (DB) đang lỗi |

- **`code` là contract.** Client rẽ nhánh theo `code`, nên đã đặt rồi thì **không đổi tên**.
- **`message`** có thể đổi câu chữ bất cứ lúc nào. Client không được dựa vào nó.
- Lỗi không phải `AppError` (SQL, panic…) luôn trả `500 INTERNAL` với câu chung chung. Chi tiết thật chỉ có trong log.

### 8.4 Endpoint hiện có

| Method | Đường dẫn | Mô tả |
| --- | --- | --- |
| `GET` | `/api/v1/health` | Liveness: process còn sống |
| `GET` | `/api/v1/health/ready` | Readiness: kết nối được DB (503 nếu không) |
| `GET` | `/api/v1/settings` | Danh sách, có phân trang |
| `GET` | `/api/v1/settings/{key}` | Một setting |
| `POST` | `/api/v1/settings` | Tạo (409 nếu trùng key) |
| `PUT` | `/api/v1/settings/{key}` | Thay thế **toàn bộ** value + description |
| `DELETE` | `/api/v1/settings/{key}` | Xóa |

> ⚠️ Chưa có xác thực: đừng mở các endpoint `settings` ra internet trước khi có module `auth`.

### 8.5 Quy tắc dữ liệu gửi lên (contract)

Hai quy tắc dưới đây là **contract** với client (n8n). Đổi chúng là đổi API.

- **Không gửi field lạ trong JSON body.** Field không có trong request DTO bị trả `400 BAD_REQUEST`, ví dụ `unknown field "descripton" in request body`. Gõ sai tên field sẽ báo lỗi ngay thay vì âm thầm mất dữ liệu. Đừng gửi lại nguyên object vừa `GET` (có `created_at`, `updated_at`) vào `PUT`.
- **Key của settings** (và mọi mã dùng trong URL có tag `identifier`) chỉ gồm chữ thường, số, `_`, `.`, `-`, bắt đầu bằng chữ hoặc số, tối đa 100 ký tự. Ví dụ hợp lệ: `site_name`, `invoice.due_days`. Không hợp lệ: `siteName`, `site name`, `a/b`.

Trước khi đổi quy tắc trên DB đang chạy, kiểm tra key cũ:

```sql
SELECT key FROM settings WHERE key !~ '^[a-z0-9][a-z0-9_.-]*$';
```

---

## 9. Middleware

Thứ tự trong `server.go` (từ ngoài vào trong):

| Middleware | Tác dụng |
| --- | --- |
| `RequestID` | Gắn ID cho mỗi request. Dùng lại `X-Request-ID` của client nếu hợp lệ, trả lại trong header response. |
| `Logger` | Một dòng log mỗi request: method, path, route, status, latency, IP, lỗi thật. |
| `Recover` | Panic → 500 JSON + log kèm stack. Server không chết. |
| `SecurityHeaders` | `nosniff`, `X-Frame-Options`, `Referrer-Policy`, CSP, `Cache-Control: no-store` (không cho trình duyệt/proxy lưu dữ liệu API); HSTS khi prod. |
| `CORS` | Cho phép trình duyệt từ `CORS_ALLOWED_ORIGINS`, trả lời preflight `OPTIONS`. |
| `BodyLimit` | Chặn body > 1 MiB (413), chống làm tràn RAM. |

Server còn có timeout (`ReadHeaderTimeout` 5s, `ReadTimeout` 30s, `WriteTimeout` 60s, `IdleTimeout` 120s). Việc chạy lâu hơn 60s phải đưa sang background job. `WriteTimeout` **không** hủy context của request, nên mỗi câu SQL còn bị PostgreSQL tự cắt sau 30s (`statement_timeout`), để query treo không giữ kết nối của pool.

Middleware nghiệp vụ (xác thực, phân quyền) **không** đặt ở đây, mà nằm trong module `auth` / `permission`.

---

## 10. Logging

`log/slog`, khởi tạo trong `internal/platform/logger`.

| `APP_ENV` | Dạng | Mức thấp nhất |
| --- | --- | --- |
| `dev` | Text dễ đọc | `Debug` |
| `prod` | JSON cho công cụ giám sát | `Info` |

```go
l.Info("server started", "port", port)   // cặp key–value, không ghép chuỗi
l.Error("connect failed", "err", err)
```

- Log, message lỗi và comment viết bằng **tiếng Anh**.
- **Không bao giờ** log mật khẩu, token, chuỗi kết nối DB, hay query string của URL.
- Mỗi dòng log request có `request_id`. Khi client báo lỗi, xin `X-Request-ID` trong response là tra được đúng dòng log.

---

## 11. Database và migrations

- Driver **pgx v5** với connection pool tối đa `PG_MAX_CONNS` kết nối. `search_path` = `PG_SCHEMA`.
- Mỗi câu SQL tối đa 30s (`statement_timeout`), luôn nhỏ hơn `WriteTimeout` 60s. Migration chạy qua migrate CLI nên không bị giới hạn này.
- `context.Context` đi từ request xuống tận câu SQL: client hủy thì truy vấn dừng theo.
- **Transaction mở ở tầng service** bằng `database.WithTx`. Repository nhận `database.DBTX`, nên cùng một hàm chạy được cả trong và ngoài transaction. Một câu SQL đơn lẻ đã atomic, nên không cần transaction.
- Lỗi DB không mong đợi được bọc (`fmt.Errorf("...: %w", err)`) rồi trả lên. Client thấy 500, log thấy nguyên nhân.

### Migrations (golang-migrate)

```powershell
task migrate:create -- create_users   # tạo 000N_create_users.up.sql + .down.sql
task migrate:up                       # chạy mọi migration chưa chạy
task migrate:down                     # lùi 1 migration
task migrate:version                  # đang ở version nào
```

- Bảng chỉ được thay đổi qua file migration. **Không sửa bảng bằng tay**, và **không sửa migration đã chạy**: muốn đổi thì tạo file mới.
- Mỗi bản phải có `down` đảo ngược chính xác `up`. Thử `up` → `down` → `up` trước khi commit.
- Schema khác `public` phải tạo trước: `CREATE SCHEMA IF NOT EXISTS <schema>;`.
- Nếu `PG_PASSWORD` có ký tự `@ : / # ? %` thì phải URL-encode trong `.env` cho migrate CLI (`@` → `%40`).

---

## 12. Lệnh thường dùng

| Lệnh | Tác dụng |
| --- | --- |
| `task run` | Chạy server |
| `task check` | fmt + vet + build + test + lint + govulncheck. **Chạy trước mỗi lần commit** |
| `task vuln` | Quét lỗ hổng đã công bố trong thư viện và Go stdlib (`govulncheck`) |
| `task test` | Chạy test |
| `task lint` | golangci-lint |
| `task swag` | Sinh lại Swagger sau khi đổi annotation |
| `task tidy` | Đồng bộ `go.mod` / `go.sum` sau khi thêm/bỏ import |
| `task build` | Build ra `bin/` |
| `task migrate:*` | Xem mục 11 |
| `task docker:up` / `task docker:down` | Bật/tắt stack Docker |

`task --list` để xem tất cả. Không cài Task thì mở `Taskfile.yml` và chạy lệnh tương ứng bằng tay.

---

## 13. Build và triển khai

### Docker (khuyến nghị)

```powershell
docker build -f docker/Dockerfile -t back_end_core .
docker run --rm -p 8765:8765 -e APP_ENV=prod -e PG_HOST=... -e PG_USER=... -e PG_PASSWORD=... -e PG_DATABASE=... -e PG_SSLMODE=require back_end_core
```

Image chỉ chứa binary (distroless, chạy bằng user không phải root), không có shell.

### Binary cho server Linux, build từ Windows

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o bin/api ./cmd/api
```

Trên server không cần cài Go và không cần file `.env`.

### Checklist production

- [ ] `APP_ENV=prod`
- [ ] `PG_SSLMODE=require` (hoặc `verify-full`), mật khẩu thật, không lấy từ `.env.example`
- [ ] `CORS_ALLOWED_ORIGINS` chỉ gồm domain frontend thật, **không** `*`
- [ ] `TRUSTED_PROXIES` khớp với nginx/load balancer (nếu có)
- [ ] `PG_MAX_CONNS` × số instance < `max_connections` của PostgreSQL
- [ ] Thời gian chờ khi tắt của nền tảng (`stop_grace_period`, `terminationGracePeriodSeconds`) > 15s
- [ ] Đã `migrate up`
- [ ] `GET /api/v1/health/ready` trả `200`
- [ ] Có module `auth` trước khi mở API ra internet

---

## 14. Quy tắc viết code

1. Chiều phụ thuộc: `cmd/api` → `modules/*` → `platform/*`. Platform không import modules.
2. `platform/server` không biết module cụ thể, chỉ nhận qua interface `Module`. Chỉ `main.go` lắp module.
3. Package con của platform không import package gốc `platform`. Middleware nhận đúng thứ cần (logger), không nhận `Deps`.
4. Chỉ `routes.go` và `handler.go` được import Gin. Service/repository chỉ nhận `context.Context` + struct thường.
5. Module không import module khác và không đọc bảng của module khác. Cần dùng chéo thì module tự khai báo interface, `main.go` truyền implementation vào.
6. Middleware nghiệp vụ (xác thực, phân quyền) nằm trong module `auth` / `permission`.
7. Transaction mở ở tầng service.
8. `context.Context` truyền từ request xuống tận câu SQL.
9. Mọi response cùng một dạng, trả qua `httpx.OK` / `httpx.Created` / `httpx.Error`. Không tự viết `gin.H`.
10. URL có tiền tố `/api/v1`.
11. Entity (`model.go`) và DTO (`dto.go`) tách file, cùng package.
12. Handler chỉ trả struct trong `dto.go`, không bao giờ trả entity. Service lo việc map.
13. Struct trong `model.go` / `dto.go` để chữ thường trừ khi bắt buộc export. Mỗi thay đổi `dto.go` là thay đổi contract: kiểm tra bên gọi (n8n, frontend) trước khi merge.
14. Comment, log, message lỗi viết bằng tiếng Anh. Comment cho identifier export bắt đầu bằng chính tên đó (`// New creates ...`).

### Quy ước Go

- Viết hoa chữ đầu thì package khác dùng được. Viết thường thì chỉ trong package.
- Từ viết tắt viết hoa toàn bộ: `HTTP`, `DB`, `ID`, `URL`.
- Tên không lặp tên package: `config.Config`, không viết `config.ConfigApp`.
- **Có `err` thì phải xử lý**: `return` lên (bọc thêm ngữ cảnh bằng `%w`) hoặc xử lý tại chỗ.
- Chỉ dùng `go` (goroutine) khi thật sự cần chạy song song. Server đã tự chạy mỗi request trong một goroutine riêng.

---

## 15. Xử lý sự cố

| Triệu chứng | Nguyên nhân | Cách xử lý |
| --- | --- | --- |
| `missing PG_USER, PG_HOST or PG_DATABASE` | Không thấy `.env` hoặc thiếu biến | Đặt `.env` ở gốc repo, chạy lệnh từ gốc repo. |
| `connect database: ping database at ...` | Sai host/port/mật khẩu, DB tắt, firewall | Kiểm tra `PG_*`. Thử kết nối bằng DBeaver/psql. |
| `listen: ... address already in use` | Cổng đang bị chiếm (thường do chạy 2 bản) | Tắt bản cũ hoặc đổi `HTTP_PORT`. |
| `missing go.sum entry` | Thêm import mới nhưng chưa cập nhật `go.sum` | `task tidy` |
| `no schema has been selected to create in` | `PG_SCHEMA` chưa tồn tại | `CREATE SCHEMA IF NOT EXISTS <schema>;` |
| migrate báo `unsupported sslmode "prefer"` | migrate CLI không hiểu `prefer` | Đặt `PG_SSLMODE=disable` hoặc `require` trong `.env`. |
| migrate báo `Dirty database version N` | Migration N lỗi giữa chừng | Sửa SQL, rồi `migrate ... force N-1` và chạy lại `up`. |
| Trình duyệt báo lỗi CORS | Origin chưa có trong `CORS_ALLOWED_ORIGINS` | Thêm đúng origin (gồm cả `http://` và cổng), restart. |
| Lỗi 500 nhưng không biết vì sao | | Xem dòng log `request failed` có cùng `request_id`, trường `err` là nguyên nhân thật. |
| `declared and not used` / `imported and not used` | Biến/import thừa | Xóa đi. Go không cho phép thừa. |
