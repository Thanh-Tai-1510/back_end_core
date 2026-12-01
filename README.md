# back_end_core

Back-end server viết bằng **Go**, tổ chức theo kiểu **modular monolith**: một server duy nhất nhưng code được chia theo từng tính năng (module). Mục tiêu là cung cấp REST API (`/api/v1/...`) cho các hệ thống khác như workflow n8n và frontend.

> Dự án đang được xây dựng theo từng bước. Mục **Trạng thái** bên dưới ghi rõ phần nào đã chạy được, phần nào còn trong kế hoạch. Phần nào đánh dấu *(dự kiến)* là thiết kế đã chốt nhưng chưa có code.

---

## Mục lục

1. [Trạng thái](#1-trạng-thái)
2. [Yêu cầu](#2-yêu-cầu)
3. [Chạy nhanh](#3-chạy-nhanh)
4. [Cấu hình (.env)](#4-cấu-hình-env)
5. [Cấu trúc thư mục](#5-cấu-trúc-thư-mục)
6. [Kiến trúc](#6-kiến-trúc)
7. [Cấu trúc một module](#7-cấu-trúc-một-module)
8. [Quy ước API](#8-quy-ước-api)
9. [Logging](#9-logging)
10. [Database và migrations](#10-database-và-migrations-dự-kiến)
11. [Lệnh thường dùng](#11-lệnh-thường-dùng)
12. [Build và triển khai](#12-build-và-triển-khai)
13. [Quy tắc viết code](#13-quy-tắc-viết-code)
14. [Xử lý sự cố](#14-xử-lý-sự-cố)

---

## 1. Trạng thái

| # | Thành phần | File | Trạng thái |
|---|---|---|---|
| 1 | Config | `internal/platform/config/config.go` | ✅ Xong |
| 2 | Logger | `internal/platform/logger/logger.go` | ✅ Xong |
| 3 | Lỗi dùng chung | `internal/platform/apperror/apperror.go` | ✅ Xong |
| 4 | Server Gin + module `health` | `internal/platform/server/server.go`, `internal/modules/health/` | 🚧 Đang làm |
| 5 | Helper HTTP (response, bind, phân trang) | `internal/platform/httpx/` | ⏳ Dự kiến |
| 6 | Middleware (request id, log, recover…) | `internal/platform/middleware/` | ⏳ Dự kiến |
| 7 | Kết nối PostgreSQL + `Deps` | `internal/platform/database/`, `internal/platform/deps.go` | ⏳ Dự kiến |
| 8 | Migrations | `migrations/` | ⏳ Dự kiến |
| 9 | Module `setting` (CRUD đầu tiên) | `internal/modules/setting/` | ⏳ Dự kiến |
| 10 | Module `auth` → `permission` → `menu` | `internal/modules/...` | ⏳ Dự kiến |

Hiện tại `cmd/api/main.go` vẫn dùng `net/http` thuần với route `GET /health`. Sau bước 4, server chuyển sang Gin và route này đổi thành `GET /api/v1/health`.

---

## 2. Yêu cầu

| Phần mềm | Phiên bản | Ghi chú |
|---|---|---|
| Go | 1.22 trở lên | Kiểm tra bằng `go version`. Cú pháp route `"GET /path"` cần từ bản 1.22. |
| PostgreSQL | 14 trở lên | Cần từ bước 7. |
| Git | bất kỳ | |

Cài Go: tải bộ cài tại <https://go.dev/dl>, cài xong **mở terminal mới** rồi chạy `go version`.

---

## 3. Chạy nhanh

```powershell
# 1. Clone và vào thư mục
git clone https://github.com/Thanh-Tai-1510/back_end_core.git
cd back_end_core

# 2. Tạo file cấu hình từ file mẫu, rồi điền giá trị thật
copy .env.example .env

# 3. Tải thư viện
go mod download

# 4. Chạy
go run ./cmd/api
```

Chạy thành công sẽ thấy log dạng:

```
time=2026-12-01T10:00:00.000+07:00 level=INFO msg="server đang chạy" port=8765
```

Kiểm tra server còn sống:

```powershell
curl http://localhost:8765/health          # hiện tại
curl http://localhost:8765/api/v1/health   # sau bước 4
```

Tắt server: bấm `Ctrl + C`.

> Luôn chạy lệnh từ **thư mục gốc repo**. File `.env` được tìm trong thư mục hiện tại của terminal, không phải thư mục chứa code.

---

## 4. Cấu hình (.env)

Toàn bộ cấu hình đọc từ **biến môi trường**. Khi dev, các biến này được nạp từ file `.env` ở gốc repo (bằng thư viện `godotenv`). Trên server thật, không cần file `.env`: biến được set trực tiếp qua Docker, systemd hoặc hosting.

**Thứ tự ưu tiên:** biến môi trường có sẵn trên máy **luôn thắng** giá trị trong `.env`.

### Biến đang dùng

| Biến | Bắt buộc | Mặc định | Ý nghĩa |
|---|---|---|---|
| `APP_ENV` | Không | `dev` | Môi trường chạy: `dev` hoặc `prod`. Quyết định dạng log và chế độ của Gin. |
| `HTTP_PORT` | Không | `8765` | Cổng server lắng nghe. |
| `PG_USER` | **Có** | — | User PostgreSQL. |
| `PG_PASSWORD` | Không | rỗng | Mật khẩu PostgreSQL. |
| `PG_HOST` | Không | rỗng | Địa chỉ PostgreSQL, ví dụ `localhost`. |
| `PG_PORT` | Không | `5445` | Cổng PostgreSQL. |
| `PG_DATABASE` | **Có** | — | Tên database. |
| `PG_SCHEMA` | Không | `public` | Schema mặc định. |

Thiếu biến bắt buộc thì server **dừng ngay lúc khởi động** với thông báo `thiếu PG_USER hoặc PG_DATABASE trong .env`. Đây là chủ ý, để lỗi cấu hình lộ ra sớm thay vì đến lúc truy vấn database mới hỏng.

### Biến còn lại trong `.env.example`

`ADMIN_*`, `SYSTEM_*`, `NOTIFICATION_FAILED_LOGIN_THRESHOLD` được giữ lại từ bản Python cũ và **chưa được code Go đọc**. Chúng sẽ được dùng khi làm module `auth`.

### Quy tắc

- **Không commit `.env`.** File này đã có trong `.gitignore`.
- **Có commit `.env.example`.** Chỉ ghi tên biến và giá trị mẫu, không ghi mật khẩu thật.
- Thêm biến mới thì cập nhật **cả ba chỗ**: `config.go`, `.env.example`, bảng ở trên.
- Biến có giá trị mặc định hợp lý thì đọc bằng `getEnv(key, fallback)`. Biến bắt buộc thì đọc bằng `os.Getenv(key)` và kiểm tra rỗng. **Không** đặt fallback cho biến bắt buộc.

---

## 5. Cấu trúc thư mục

```
back_end_core/
├── cmd/
│   └── api/
│       └── main.go                 # Điểm khởi chạy: đọc config, tạo logger, LẮP MODULE, chạy server
├── migrations/                     # (dự kiến) File SQL đánh số, chạy theo thứ tự
│   ├── 0001_init.up.sql
│   └── 0001_init.down.sql
├── internal/
│   ├── platform/                   # HẠ TẦNG dùng chung — KHÔNG được import modules
│   │   ├── deps.go                 # (dự kiến) struct Deps {Config, Log, DB} truyền cho module
│   │   ├── config/config.go        # ✅ Đọc .env + biến môi trường vào struct Config
│   │   ├── logger/logger.go        # ✅ Tạo *slog.Logger (text khi dev, JSON khi prod)
│   │   ├── apperror/apperror.go    # ✅ Kiểu lỗi chung: Status + Code + Message
│   │   ├── database/database.go    # (dự kiến) pgxpool + helper transaction
│   │   ├── httpx/                  # (dự kiến) Trả JSON thống nhất, bind + validate, phân trang
│   │   ├── middleware/             # (dự kiến) Request ID, log request, recover, security headers, rate limit
│   │   └── server/server.go        # 🚧 Tạo Gin, interface Module, nhóm /api/v1, tắt server an toàn
│   └── modules/                    # NGHIỆP VỤ — mỗi module là một package
│       ├── health/                 # 🚧 Kiểm tra server còn sống
│       ├── auth/                   # (dự kiến) Đăng nhập, token, middleware xác thực
│       ├── permission/             # (dự kiến) Quyền, middleware phân quyền
│       ├── menu/                   # (dự kiến)
│       └── setting/                # (dự kiến) Module CRUD mẫu
├── .env                            # Cấu hình thật — KHÔNG commit
├── .env.example                    # Cấu hình mẫu — có commit
├── .gitignore
├── go.mod                          # Tên module + danh sách thư viện
└── go.sum                          # Mã kiểm tra thư viện — có commit
```

### Vì sao chia như vậy

- **`cmd/`** chứa các chương trình chạy được. Mỗi thư mục con là một file thực thi. Hiện chỉ có `api`. Sau này có thể thêm `cmd/migrate`, `cmd/worker`…
- **`internal/`**: Go **cấm** repo khác import code nằm trong thư mục này. Nhờ đó toàn bộ lõi của server là riêng tư.
- **`platform/`** là phần hạ tầng: không chứa nghiệp vụ, module nào cũng dùng được.
- **`modules/`** chia theo **tính năng** chứ không chia theo tầng kiểu `controllers/`, `services/`. Thêm hay xóa một tính năng chỉ đụng đến một thư mục.

> Hiện tại code server đang nằm ở `internal/server/server.go`. Theo thiết kế, file này sẽ chuyển vào `internal/platform/server/server.go`.

---

## 6. Kiến trúc

### 6.1 Chiều phụ thuộc

```
cmd/api  ──▶  modules/*  ──▶  platform/*
   │                              ▲
   └──────────────────────────────┘
```

- `cmd/api` (main) biết **tất cả**, và là nơi duy nhất lắp ráp mọi thứ.
- `modules/*` được dùng `platform/*`.
- `platform/*` **không bao giờ** import `modules/*`.
- Module **không import** module khác.

Go cấm import vòng. Vi phạm chiều phụ thuộc này sớm muộn sẽ khiến code không build được.

### 6.2 Server không biết module cụ thể

`platform/server` chỉ biết đến một **interface**:

```go
type Module interface {
	RegisterRoutes(r *gin.RouterGroup)
}
```

Struct nào có method `RegisterRoutes` đúng chữ ký này thì **tự động** được coi là một `Module`. Go không cần từ khóa `implements`.

Việc lắp module diễn ra trong `main.go`:

```go
srv := server.New(cfg,
	health.New(),
	setting.New(deps),   // (dự kiến)
	menu.New(deps),      // (dự kiến)
)
```

Thêm module mới chỉ cần **thêm 1 dòng** ở đây. Code của server không phải sửa.

### 6.3 Luồng khởi động

```
main()
 ├─ config.Load()        đọc .env → *Config     (lỗi → in ra, os.Exit(1))
 ├─ logger.New(env)      tạo *slog.Logger
 ├─ database.Connect()   (dự kiến) mở pool kết nối PostgreSQL
 ├─ server.New(cfg, modules...)
 │     ├─ gin.New() + middleware
 │     ├─ nhóm /api/v1
 │     └─ mỗi module gọi RegisterRoutes(api)
 └─ srv.ListenAndServe()  chặn ở đây, phục vụ request cho đến khi tắt
```

### 6.4 Luồng một request

```
Client
  │  GET /api/v1/settings/abc
  ▼
Middleware: Recover → RequestID → Logging        (dự kiến bước 6)
  ▼
Router Gin → module setting
  ▼
handler.go      đọc tham số, bind + validate      ← chỉ tầng này biết Gin
  ▼
service.go      nghiệp vụ, mở transaction          ← nhận context.Context + struct thường
  ▼
repository.go   câu SQL                            ← nhận context.Context + struct thường
  ▼
PostgreSQL
```

Khi có lỗi, lỗi đi ngược lên như sau:

```
repository   không tìm thấy dòng
service      return apperror.NotFound("không tìm thấy cài đặt")
handler      chuyển err cho httpx
httpx        đọc Status/Code/Message → ghi JSON
Client nhận: 404 {"error":{"code":"NOT_FOUND","message":"không tìm thấy cài đặt"}}
```

---

## 7. Cấu trúc một module

Mỗi module là **một package** gồm các file sau:

```
internal/modules/setting/
├── routes.go       # New(deps) + RegisterRoutes(r *gin.RouterGroup): khai báo URL
├── handler.go      # HTTP: bind request → gọi service → trả JSON
├── service.go      # Nghiệp vụ + transaction. KHÔNG biết gì về HTTP
├── repository.go   # Câu SQL. KHÔNG biết gì về HTTP
└── model.go        # Entity + DTO request/response
```

**Không** tách thành thư mục con kiểu `setting/handler/`, `setting/service/`. Cách đó tạo ra nhiều package nhỏ, dễ import vòng, và tên bị lặp (`service.SettingService`).

### Thêm một module mới

1. Tạo thư mục `internal/modules/<tên>/`.
2. Viết `routes.go` với struct `Module`, hàm `New(...)` và method `RegisterRoutes`.
3. Viết lần lượt `model.go` → `repository.go` → `service.go` → `handler.go`.
4. Nếu cần bảng mới, thêm file migration vào `migrations/`.
5. Thêm 1 dòng `<tên>.New(deps)` vào `server.New(...)` trong `main.go`.

### Khi module cần dùng chức năng của module khác

Ví dụ `menu` cần kiểm tra quyền. **Không** import thẳng `permission`. Thay vào đó:

```go
// trong package menu: tự khai báo thứ mình cần
type PermissionChecker interface {
	Can(ctx context.Context, userID, perm string) bool
}
```

Sau đó `main.go` truyền service của `permission` vào `menu.New(...)`. Làm vậy thì hai module không phụ thuộc trực tiếp vào nhau.

Module **không đọc bảng** của module khác. Cần dữ liệu của module nào thì gọi qua service của module đó.

---

## 8. Quy ước API

### 8.1 Đường dẫn

- Mọi API nằm dưới tiền tố **`/api/v1`**.
- Mỗi module dùng một tiền tố riêng: `/api/v1/settings`, `/api/v1/menus`…
- Khi cần thay đổi làm hỏng tương thích (đổi dạng response, đổi tên trường), tạo `/api/v2`, **không sửa** `/v1` mà các workflow n8n đang gọi.

### 8.2 Dạng response (dự kiến bước 5)

Thành công:

```json
{ "data": { ... } }
```

Lỗi:

```json
{ "error": { "code": "NOT_FOUND", "message": "không tìm thấy cài đặt" } }
```

Mọi lỗi, **kể cả 404 do sai đường dẫn và 405 do sai method**, đều trả về đúng dạng này. Gin sẽ được cấu hình `NoRoute` và `NoMethod` để đảm bảo điều đó.

### 8.3 Mã lỗi

Định nghĩa trong `internal/platform/apperror/apperror.go`:

| Hàm | HTTP | `code` | Dùng khi |
|---|---|---|---|
| `apperror.BadRequest(msg)` | 400 | `BAD_REQUEST` | Dữ liệu gửi lên sai hoặc thiếu |
| `apperror.Unauthorized(msg)` | 401 | `UNAUTHORIZED` | Chưa đăng nhập, token sai hoặc hết hạn |
| `apperror.Forbidden(msg)` | 403 | `FORBIDDEN` | Đã đăng nhập nhưng không có quyền |
| `apperror.NotFound(msg)` | 404 | `NOT_FOUND` | Không tìm thấy dữ liệu |
| `apperror.Conflict(msg)` | 409 | `CONFLICT` | Trùng dữ liệu, ví dụ email đã tồn tại |
| `apperror.Internal(msg)` | 500 | `INTERNAL` | Lỗi hệ thống |

- **`code` là hợp đồng với client.** n8n và frontend rẽ nhánh xử lý dựa vào `code`. Đã đặt rồi thì **không đổi tên**.
- **`message`** dành cho người đọc, có thể đổi câu chữ thoải mái.
- Lỗi không phải `AppError` (lỗi SQL, mất kết nối…) **luôn** được trả về dạng `500 INTERNAL` với câu chung chung. Chi tiết lỗi thật chỉ ghi vào log, không bao giờ gửi ra ngoài.

### 8.4 Endpoint hiện có

| Method | Đường dẫn | Mô tả | Trạng thái |
|---|---|---|---|
| `GET` | `/health` | Trả chữ, báo server còn sống | ✅ Hiện tại |
| `GET` | `/api/v1/health` | `{"status":"ok"}` | 🚧 Sau bước 4, **thay thế** `/health` |

> Khi chuyển sang bước 4, mọi nơi đang gọi `/health` (n8n, công cụ giám sát) phải đổi sang `/api/v1/health`.

---

## 9. Logging

Dùng thư viện chuẩn `log/slog` của Go, khởi tạo trong `internal/platform/logger/logger.go`.

| `APP_ENV` | Dạng log | Mức thấp nhất được ghi |
|---|---|---|
| `dev` (mặc định) | Text, dễ đọc bằng mắt | `Debug` |
| `prod` | JSON, cho công cụ giám sát đọc | `Info` |

Ví dụ dạng text:

```
time=... level=INFO msg="server đang chạy" port=8765
```

Ví dụ dạng JSON:

```json
{"time":"...","level":"INFO","msg":"server đang chạy","port":"8765"}
```

### Cách ghi log

```go
l.Debug("câu query", "sql", q)                   // chi tiết để dò lỗi khi dev
l.Info("server đang chạy", "port", port)          // sự kiện bình thường
l.Warn("đăng nhập sai", "user", username)         // bất thường nhưng vẫn chạy được
l.Error("kết nối DB lỗi", "err", err)             // có lỗi
```

- Ghi theo dạng **cặp key–value**, không ghép chuỗi. Viết `l.Info("x", "id", id)`, đừng viết `l.Info("x " + id)`.
- **Không bao giờ** log mật khẩu, token, hay chuỗi kết nối database.

---

## 10. Database và migrations (dự kiến)

- Driver: **pgx v5**, dùng connection pool (`pgxpool`).
- Chuỗi kết nối được dựng từ các biến `PG_*` trong config.
- **Transaction mở ở tầng service**, không mở ở handler.
- `context.Context` được truyền từ request xuống tận câu SQL. Client hủy request thì truy vấn cũng dừng theo.
- Thay đổi bảng **chỉ** qua file trong `migrations/`, đánh số tăng dần (`0001_`, `0002_`…), mỗi bản có cả file `up` và `down`. Không sửa bảng bằng tay trên database.

---

## 11. Lệnh thường dùng

| Lệnh | Tác dụng |
|---|---|
| `go run ./cmd/api` | Biên dịch và chạy ngay, dùng khi đang code |
| `go build -o bin\api.exe ./cmd/api` | Tạo file chạy được |
| `go build ./...` | Biên dịch **toàn bộ** package để bắt lỗi |
| `go vet ./...` | Bắt các lỗi hay gặp mà compiler bỏ qua |
| `go fmt ./...` | Tự định dạng code theo chuẩn Go |
| `go mod tidy` | Thêm thư viện còn thiếu, xóa thư viện không dùng trong `go.mod` |
| `go get <thư viện>` | Cài thêm thư viện, ví dụ `go get github.com/gin-gonic/gin` |
| `go test ./...` | Chạy toàn bộ test |

**Trước khi commit**, chạy theo thứ tự:

```powershell
go fmt ./...
go vet ./...
go build ./...
go test ./...
```

---

## 12. Build và triển khai

### Build cho máy đang dùng

```powershell
go build -o bin\api.exe ./cmd/api
.\bin\api.exe
```

### Build cho server Linux từ máy Windows

Go build được cho hệ điều hành khác mà không cần cài thêm gì:

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o bin/api ./cmd/api
```

Chép file `bin/api` lên server, set biến môi trường (`APP_ENV=prod`, `PG_*`…) rồi chạy `./api`. Trên server **không cần** cài Go và **không cần** file `.env`.

Nên thêm `bin/` vào `.gitignore` để không commit file build.

### Checklist trước khi chạy production

- [ ] `APP_ENV=prod` (log dạng JSON, Gin ở release mode)
- [ ] Đủ biến `PG_*`, mật khẩu không lấy từ `.env.example`
- [ ] Đã chạy migrations
- [ ] `GET /api/v1/health` trả về `200`

---

## 13. Quy tắc viết code

1. **Chiều phụ thuộc:** `cmd/api` → `modules/*` → `platform/*`. Platform không import modules.
2. **`platform/server` không biết module cụ thể**, chỉ nhận module qua interface `Module`. Chỉ `main.go` lắp module.
3. **Package con của platform không import ngược lên package gốc `platform`.** Middleware nhận đúng thứ nó cần (ví dụ logger), không nhận cả `Deps`.
4. **Chỉ `routes.go` và `handler.go` được import Gin.** Service và repository chỉ nhận `context.Context` cùng struct thường.
5. **Module không import module khác và không đọc bảng của module khác.** Cần dùng chéo thì module tự khai báo interface, `main.go` truyền phần cài đặt vào.
6. **Middleware riêng của nghiệp vụ** (xác thực, phân quyền) nằm trong module `auth` / `permission`, không đặt trong `platform/middleware`.
7. **Transaction mở ở tầng service.**
8. **`context.Context` được truyền từ request xuống tận câu SQL.**
9. **Mọi response có cùng một dạng**, kể cả 404 và 405.
10. **URL có tiền tố `/api/v1`.**

### Quy ước Go cần nhớ

- Tên **viết hoa chữ đầu** thì package khác dùng được (`Load`, `New`, `HTTPPort`). Viết thường thì chỉ dùng trong package (`getEnv`).
- Từ viết tắt viết hoa toàn bộ: `HTTP`, `DB`, `ID`, `URL`.
- Tên kiểu không lặp lại tên package: viết `config.Config`, `apperror.AppError`, không viết `config.ConfigApp`.
- **Hễ có `err` thì phải xử lý**: in lỗi rồi dừng, hoặc `return` lỗi lên. Không bỏ qua.
- `:=` để **tạo biến mới**, `=` để **gán lại** biến đã có.

---

## 14. Xử lý sự cố

| Triệu chứng | Nguyên nhân | Cách xử lý |
|---|---|---|
| `thiếu PG_USER hoặc PG_DATABASE trong .env` | Không tìm thấy `.env`, hoặc file thiếu biến | Đặt `.env` ở **gốc repo** và chạy lệnh từ gốc repo. Kiểm tra file có đủ `PG_USER`, `PG_DATABASE`. |
| Đã `setx` biến nhưng chương trình không nhận | `setx` chỉ áp dụng cho cửa sổ **mở sau đó** | Đóng hẳn PowerShell (và VS Code) rồi mở lại. Hoặc dùng `$env:TEN="..."` để áp dụng ngay trong cửa sổ hiện tại. |
| `expected 'package', found 'EOF'` | Có file `.go` rỗng | Thêm dòng `package <tên thư mục>` vào đầu file, hoặc xóa file. |
| `imported and not used` | Import thư viện mà không dùng | Xóa dòng import đó. |
| `undefined: X` | Gọi hàm hoặc biến chưa khai báo, hoặc tên viết thường ở package khác | Kiểm tra lại tên và chữ hoa/thường. |
| `no new variables on left side of :=` | Dùng `:=` cho biến đã có | Đổi thành `=`. |
| `*X does not implement Y` | Chữ ký method không khớp interface | So lại tên method, tham số, dấu `*`. |
| Log báo "server đang chạy" nhưng không truy cập được | Cổng bị chiếm hoặc sai, và lỗi của `ListenAndServe` bị bỏ qua | Luôn kiểm tra `err` của `ListenAndServe`. Đổi `HTTP_PORT` sang cổng khác. |
| Route trả 404 dù code có khai báo | Gọi thiếu tiền tố `/api/v1` | Gọi đúng đường dẫn đầy đủ. |
