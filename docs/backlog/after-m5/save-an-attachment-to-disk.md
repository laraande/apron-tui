# Save an attachment to disk (the user decides)

- **Kind:** feature
- **What:** a key on an `upload` card (and `apron-tui get <link>`) that
  saves the file on the machine running apron-tui, such as a log or a
  patch sent to the Pi. Discussed 2026-12-06 with the design for sending
  files; not decided.
- **Proposal:** `GET url` over `https`, on the server's origin only, no
  credentials and no redirects (DESIGN §9.5, as for live text). The name
  is the embed's `title` through a strict file-name filter (no `/`, no
  leading `.`, no control or bidi characters), saved under
  `~/Downloads` or a `download_dir` setting, never over an existing file:
  created with `O_CREAT|O_EXCL|O_NOFOLLOW`, the next name (`report (1).pdf`)
  tried on `EEXIST`, so a dangling symlink there is not followed; mode 0600
  and a size cap that asks above it. The row shows progress; `x` cancels.
- **Why later, and a decision:** DESIGN §9.5 says upload contents are
  never fetched, but for a preview whose `og.image.url` names the file
  itself (M3.12b). This reverses that rule, so the user decides first. `o`
  (copy the link, open it on the phone or the Mac) covers the usual case
  under rex.
- **Done when:** a saved file matches the upload byte for byte; hostile
  titles (`../../.bashrc`, `.ssh`, bidi, 10 000 characters) save under a
  safe name in the download directory; an existing file is never
  replaced; a redirect or another origin is refused.
