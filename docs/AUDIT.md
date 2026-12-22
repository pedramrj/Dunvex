# Audit trail

[فارسی در پایین ↓](#گزارش-کارهای-ادمین‌ها)

**Security › Admin audit trail** (owners) lists every change made in the panel or through the API, and every refused
attempt, newest first. Each line says:

- **who**: the admin, and whether through the panel (session) or an API key (its prefix);
- **what**: the route (`PUT /users/{id}`), what it acted on (`user 12 (ali)`) and the request;
- **the result**: done, refused (no permission, a read-only key, the wallet rule) or an error, with the status code and
  the reason;
- **what changed**, for users and admins: `dataLimit: 10737418240 → 21474836480; note: "" → "upgraded"`;
- the address it came from and a request id (also sent back as `X-Request-Id`).

Passwords, keys, tokens, TOTP secrets and VPN credentials (UUIDs, passwords) are masked (`•••`, or "changed" in the
list of changes) before anything is written; uploaded files (backups, receipts) are never kept. Lines are kept for 180
days. Search by route, user or detail, filter by result, page back through older lines, and export the selection as
CSV.

API: `GET /audit` (owner) with `q`, `result` (`ok`, `denied`, `failed`), `actor` (admin id), `from` and `to` (Unix
seconds), `before` (a line id, for the next page), `limit`, and `format=csv`.

---

# گزارش کارهای ادمین‌ها

**امنیت › گزارش کارهای ادمین‌ها** (فقط مالک) هر تغییری را که از پنل یا API انجام شده نشان می‌دهد، و هر تلاشی را که رد شده، از جدید به قدیم.
هر خط می‌گوید چه کسی (و از پنل یا با کدام کلید API)، چه کاری روی چه چیزی، با چه نتیجه‌ای، و برای کاربران و ادمین‌ها چه چیزی تغییر کرد.
رمزها، کلیدها، توکن‌ها و اطلاعات ورود VPN پیش از ثبت پوشانده می‌شوند و فایل‌های آپلودشده هرگز نگه داشته نمی‌شوند.
خط‌ها ۱۸۰ روز می‌مانند. می‌توانید جستجو کنید، بر اساس نتیجه فیلتر کنید و خروجی CSV بگیرید.
