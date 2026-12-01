# Hợp đồng argv và usage cho CLI

Status: Completed

## Mục tiêu và giới hạn

Áp dụng hợp đồng đã thống nhất cho toàn bộ lệnh và subcommand LeeDevKit, bao gồm lệnh ẩn và alias. Sai cú pháp trả lỗi, exit khác 0 và usage của cấp liên quan; `--help`/`-h` trả usage đúng cấp, exit 0, không thực hiện hành động. Lỗi vận hành sau parse không bắt buộc có usage. Không diễn giải lại argv do lệnh khác sở hữu; giữ nguyên token sau `--` khi hợp đồng lệnh hỗ trợ chuyển tiếp. Không truy cập mạng, Docker hoặc dữ liệu thật trong test argv.

## Công việc

- [x] Lập bảng từ dispatch và từng parser: lệnh, alias, usage, đối số hợp lệ, ranh giới chuyển tiếp, hành vi JSON/protocol hiện có. Đối chiếu danh sách với source, không chỉ help; đánh dấu thay đổi tương thích cần thiết.
- [x] Thêm test bảng cho dispatch cấp gốc và từng cấp subcommand: sai tên, thiếu/thừa đối số, flag sai hoặc thiếu giá trị; xác nhận exit khác 0 và usage đúng cấp. Dùng fixture riêng, process giả; ghi nhận test đỏ trước khi sửa.
- [x] Thêm test `--help`/`-h` ở mọi cấp có thể yêu cầu help, kể cả `update --help`: exit 0, usage đúng cấp, không gọi process/network hay thay đổi file. Kiểm tra riêng nơi token thuộc đối số chuyển tiếp để không chặn help của chương trình đích.
- [x] Bổ sung test ranh giới: token sau `--`, lệnh có argv chuyển tiếp không cần `--`, lỗi vận hành sau parse, JSON/protocol và lệnh hợp lệ; so sánh từng token và bảo vệ hợp đồng output máy hiện có.
- [x] Sửa parser/dispatch và usage tối thiểu theo từng nhóm; tái sử dụng cấu trúc sẵn có, không thêm framework. Bảo đảm xác thực trước tác dụng phụ; giữ nguyên hành vi hợp lệ và chuyển tiếp. Chỉ gom helper khi loại bỏ lặp thực tế.
- [x] Kiểm tra lại bảng bao phủ với dispatch và test, ghi rõ ngoại lệ có lý do; cập nhật tài liệu hoặc changelog nếu thay đổi hợp đồng công khai.
- [x] Xác minh cuối: chạy test tập trung qua target phù hợp; build CLI nguồn hiện tại bằng `scripts/build-local.sh`, kiểm tra hành vi thông qua `./leedevkit` trong môi trường cô lập; chạy `leedevkit test all --compact` và báo pass/fail, giới hạn. Không thay CLI global, commit hoặc push.

## Đối chiếu dispatch và ranh giới

- Gốc: help, version/--version/-v; test và targets; run và exec; doctor; dev up/down/clean/ps/logs/exec/restart/watch/migrate up/status; skills list/add/remove/install/update; mcp --stdio/playwright; init; update/upgrade; launcher `bin/leedevkit`.
- Các lệnh còn lại: coverage, generated, sync:api, migrate:run/revert/status, db:query, debug mcp, fmt:infra (không hỗ trợ thực thi).
- Flag giao thức: --plan-lifecycle/run/test/gates, --resolve-modes/test-targets/provider nhận JSON trên stdin; argv dư bị từ chối trước khi đọc stdin. Không thay format JSON.
- Ranh giới: run chuyển argv sau TOOL; exec và dev exec chuyển argv sau service; Playwright chuyển argv sau `--`; SQL của db:query là một chuỗi do người dùng sở hữu, có thể bắt đầu `--` comment (`db:query --help` / `-h` vẫn trả usage theo quy ước `<command> --help`). Không phân loại các token chuyển tiếp này là flag LeeDevKit.
- Tương thích: init/generated/dev từ chối argv dư từng bị bỏ qua; update từ chối version rỗng; dev migrate từ chối up cùng --check; exec giữ đối số rỗng sau tên chương trình; `bin/leedevkit` chỉ xử lý shortcut help/version khi không có đối số theo sau.

## Hoàn tất khi

Mỗi nhánh dispatch có trường hợp test phù hợp hoặc ngoại lệ chuyển tiếp được chứng minh; lỗi cú pháp không gây tác dụng phụ; help đúng cấp; test tập trung và full regression đạt. Báo riêng các thay đổi tương thích và kiểm tra chưa thực hiện.
