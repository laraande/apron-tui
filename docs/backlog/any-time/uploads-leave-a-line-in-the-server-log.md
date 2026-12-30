# Refused and failed uploads leave a line in the server panel's log

- **Kind:** enhancement
- **What:** when `/upload` refuses a file or an upload fails, the `F3` log
  (`/log`) of that server gets a line with the time, room, file name and full
  reason. Today the reason a file was refused only shows on the status line,
  and can't be read again once that clears. A failed upload's reason stays in
  its red row, and is lost once that is discarded. The line says when nothing
  was sent, so it isn't taken for a server error.
- **Why later:** found in use on 2026-12-30, after the last slice of `/upload`
  was already in review. Repeating the command shows a refusal again.
- **Done when:** a file refused by apron-tui's own checks, one over the
  server's limits and an upload that fails while sending each leave one line in
  that server's log. The text is sanitized, with no upload address or token in
  it.
