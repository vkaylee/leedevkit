# Checklist: Docker network riêng cho dự án

- [ ] **1. Dev stack:** smoke test Docker xác nhận DNS, network lifecycle; hai Compose test fixture song song phân giải đúng DB riêng. Còn kiểm tra cấu hình network phức tạp và test qua CLI.
- [ ] **2. Lifecycle dev:** tích hợp `exec --dev` và đường khởi động dev khác; giữ test cô lập, xác minh env và lifecycle.
- [ ] **Checkpoint 1:** xác minh dev DNS, test song song, provider compatibility và review thay đổi.
- [x] **3. Playwright:** fallback project network, test precedence và browser_navigate tới UI fixture thành công.
- [ ] **4. Debug MCP:** MCP ping và HTTP GET nội bộ trả 200; chưa có DB adapter để truy vấn DB.
- [ ] **Checkpoint 2:** kiểm tra biên bảo mật, network thiếu/sai label, lỗi daemon và provider.
- [ ] **5. Regression:** chạy `scripts/build-local.sh`, kiểm tra `./leedevkit`, `leedevkit test all --compact`, smoke test DNS/UI và vòng đời network; báo mọi bước bị chặn.
