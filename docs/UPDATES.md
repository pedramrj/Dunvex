# Updates that take themselves back

Every way Dunvex updates itself keeps the binary it replaces and lets a bad version give way on its own:

- **Checked before it switches.** The release's file must match its published SHA-256 (GitHub's digest, or the
  release's own `.sha256`); a release without one is not installed. The panel's updater and a node's run the new
  binary (`dunvex version`) beside the old one before swapping.
- **The old binary stays** as `/usr/local/bin/dunvex.previous`, with a marker `dunvex.rollback`.
- **Three starts to come up.** Each start of the new version counts in the marker; once it has run for 90 seconds
  with its database open and its port listening, the marker goes. A version that crashes, cannot open its database or
  cannot listen three times in a row puts `dunvex.previous` back and exits, and systemd starts the previous version.
  The event log then says so ("a new version did not come up, so the previous one came back").
- **One server first.** *Update everything* updates one node, waits up to three minutes for it to answer on the new
  version, and only then the rest (three at a time). If the first does not come back, the others are not touched.
- **Same cores for the same release.** The release build takes sing-box and amneziawg-go from `scripts/cores.lock`
  (exact tags and the commits they must point at) and publishes `BUILD-MANIFEST.txt` with what it was built from.

To go back by hand: `systemctl stop dunvex && cp /usr/local/bin/dunvex.previous /usr/local/bin/dunvex && systemctl start dunvex`.

---

# به‌روزرسانی‌ای که خودش برمی‌گردد

هر به‌روزرسانی Dunvex نسخهٔ قبلی را نگه می‌دارد. اگر نسخهٔ تازه سه بار پشت سر هم بالا نیاید (کرش کند، دیتابیس را باز نکند یا پورت را نگیرد)، خودش نسخهٔ قبلی را برمی‌گرداند؛ بدون SSH.
فایل باید با چک‌سام منتشرشده بخواند، وگرنه نصب نمی‌شود. «به‌روزرسانی همه» اول یک سرور را به‌روز می‌کند و تا آن سالم برنگردد، بقیه را دست نمی‌زند.
