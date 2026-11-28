# Kế hoạch: Docker network riêng cho dự án

## Mục tiêu

Dev stack và công cụ LeeDevKit liên lạc qua network riêng, không cần hardcode tên network Compose. Stack test vẫn cô lập theo từng lượt chạy. Kế hoạch này chưa bao gồm triển khai DB adapter hoặc thay đổi `db:query`.

## Quyết định

- Tên mặc định: `<project.namespace>-net`; nếu không có namespace, dùng `leedevkit-<hash-path>-net`. Cho phép tùy chọn `project.network`. Hai repo dùng cùng namespace sẽ dùng cùng tên; báo lỗi nếu ownership không khớp, không tự nhận network lạ.
- Dev và tools dùng project network; test dùng network riêng theo Compose project của lượt chạy. Giữ `network_mode: none`, `host`, `service:...` và các mode khác.
- Network do LeeDevKit tạo có label ownership; kiểm tra label trước khi tái sử dụng. Không xóa network khi `dev down`, `dev clean` hoặc dọn test. Không silently bỏ qua lỗi tạo network hay lỗi đọc Compose config; báo lỗi trước khi thay đổi stack.
- Compose override chỉ thêm network, giữ các network và cấu hình hiện có, kể cả implicit `default`. Không sửa Compose của người dùng. File tạm chỉ được xóa sau khi tất cả lệnh cần nó hoàn tất.
- Debug MCP tiếp tục kiểm tra môi trường, service, Compose config và ownership; không bỏ qua kiểm tra service khi dùng project network. Danh sách `approved_networks` tường minh tiếp tục có hiệu lực. Project network không tự tạo DB adapter: `internal/debug/runtime.go` hiện trả `database adapter not configured` cho truy vấn.
- Playwright ưu tiên `--network`, `PLAYWRIGHT_MCP_NETWORK`, `[mcp.playwright].network`, sau đó mới dùng project network. Không tự tạo network do người dùng chỉ định qua Playwright.

## Phụ thuộc

`1. Dev network` → `2. Exec dev`, `3. Playwright`, `4. Debug` → `5. Regression và kiểm tra thực tế`.

## Công việc

### 1. Dev stack có network riêng

**Phạm vi:** `internal/config/config.go`, `cmd/leedevkit/dev.go`, helper network mới và test tương ứng; cập nhật template cấu hình.

- Thêm phân giải tên, validate tên và ownership; xử lý create đồng thời bằng inspect lại và xác minh label. Kiểm tra capability provider trước khi mutation.
- Dùng resolved Compose config để tạo override gắn network cho service hợp lệ; giữ implicit default, network tùy biến, profile và network đã khai báo. Nếu Compose config không hợp lệ, fail closed.
- `dev up` dùng override; `down`/`clean` không xóa network external. Xử lý override nhất quán với các lệnh Compose khác nếu cần để không tạo orphan hoặc làm thay đổi topology ngoài ý muốn.
- **Tiêu chí:** hai lần `up` dùng lại đúng network; service liên lạc qua DNS hiện có; service `network_mode` không đổi; network lạ hoặc lỗi config bị từ chối.
- **Kiểm tra:** unit test tên, label, race, Compose merge, lỗi và cleanup; smoke test Compose thật. Chạy `leedevkit test all --unit-only --compact`.

### 2. Exec và lifecycle dev dùng cùng network

**Phạm vi:** `cmd/leedevkit/exec.go`, `cmd/leedevkit/dev_migrate.go`, `cmd/leedevkit/main.go`, `internal/run/` nếu cần, cùng test tương ứng. Phụ thuộc: 1.

- Đồng bộ cấu hình Compose cho `exec --dev` khi tạo service và các lệnh dev khởi động service khác; kiểm tra đường `run --project dev` theo hành vi thực tế thay vì giả định cấu hình trùng `dev up`.
- Truyền `LEEDEVKIT_PROJECT_NETWORK` cho dev, không để biến host làm test stack vô tình dùng network dev. Không tự gắn lại container đang chạy; báo rõ khi cần `dev up` để tạo lại.
- **Tiêu chí:** container dev được khởi động qua các đường hỗ trợ gắn network; `restart`, `migrate`, `down` giữ hành vi hiện tại; test và exec non-dev không tự gắn network dev.
- **Kiểm tra:** unit test argv/env và Compose lifecycle; smoke test `dev up`, `exec --dev`, `dev down`.

### Checkpoint 1

- [ ] Dev container resolve được service cùng stack; network cũ không mất.
- [ ] Hai test run và dev không chia sẻ project network hoặc DNS alias.
- [ ] Review thay đổi hành vi, kết quả kiểm tra và provider compatibility.

### 3. Playwright dùng network dự án

**Phạm vi:** `cmd/leedevkit/mcp_playwright.go`, test tương ứng. Phụ thuộc: 1.

- Áp dụng thứ tự ưu tiên đã chốt; ensure và xác minh ownership của network mặc định trước khi chạy container. `--build-only` không tạo network.
- **Tiêu chí:** Playwright mặc định truy cập UI qua tên service; override hiện có vẫn hoạt động.
- **Kiểm tra:** test precedence và lỗi network; smoke test UI qua Playwright MCP với stack dev fixture.

### 4. Debug MCP dùng network dự án

**Phạm vi:** `internal/debug/manifest.go`, `internal/debug/launch.go`, `cmd/leedevkit/main.go`, test debug. Phụ thuộc: 1.

- Nếu manifest không chỉ định `approved_networks`, chọn project network sau khi kiểm tra ownership và ràng buộc environment/service; manifest tường minh tiếp tục chọn network đã phê duyệt. Tái sử dụng `ValidateComposeConfig`, `ResolveNetworkNames`, `ValidateNetworkOwner` và `WriteOverride` khi phù hợp.
- Không nới hạn chế production, service, đường dẫn hay container hardening. Không coi nhãn network đơn lẻ là chứng minh service thuộc Compose project được duyệt.
- **Tiêu chí:** debug HTTP service dev hoạt động; network lạ, service không được duyệt và production bị từ chối; cấu hình cũ vẫn hoạt động.
- **Kiểm tra:** unit test positive/negative và smoke test Debug MCP trên fixture. DB query vẫn báo adapter chưa cấu hình; chỉ xác nhận kết nối mạng DB, không tuyên bố đã hỗ trợ truy vấn.

### Checkpoint 2

- [ ] Playwright và Debug MCP kết nối đúng dev stack, không mở rộng quyền ngoài phạm vi đã duyệt.
- [ ] Thử network không có label, label sai, network thiếu, provider thiếu capability và daemon lỗi.

### 5. Regression và kiểm tra thực tế

**Phạm vi:** test regression, template/tài liệu cần thiết; `cmd/leedevkit/doctor.go` chỉ khi cần hiển thị tên network. Phụ thuộc: 1–4.

- Kiểm tra chạy hai test stack đồng thời cùng dev; Compose DNS không trỏ sang DB stack khác. Giữ các network test riêng và `network_mode: none` của Go toolchain.
- Xác minh network external tồn tại qua `dev down`/`clean`, không bị `doctor` sweep xóa; không tự xóa network hoặc volume của người dùng.
- **Tiêu chí:** toàn bộ regression đạt; test live chứng minh kết nối UI và cô lập DB; tài liệu ghi rõ giới hạn DB adapter, ownership, xung đột namespace và vòng đời network.
- **Kiểm tra:** `scripts/build-local.sh`, kiểm thử CLI hiện tại qua `./leedevkit ...`, rồi `leedevkit test all --compact`. Dùng Docker trực tiếp chỉ cho smoke test topology/DNS khi target LeeDevKit không kiểm tra được; ghi rõ lý do và kết quả. Nếu môi trường không hỗ trợ, báo bước bị chặn, không coi dry-run là pass.

## Giới hạn cần xử lý khi triển khai

- Các lần chạy cùng namespace nhưng khác repo và việc đổi/di chuyển đường dẫn fallback cần chẩn đoán rõ; tên theo path không ổn định khi di chuyển repo.
- Network mặc định có thể mở thêm kết nối giữa các service dev vốn được tách mạng; kiểm tra tác động bảo mật trước khi thêm service. Không tự gắn `host`/`none`.
- `db:query` hiện dùng tên container và thông tin DB hardcode; không sửa trong phạm vi này. Debug DB thực sự cần adapter riêng và quyết định bảo mật riêng.
