# Take off one attached file, not only the last

- **Kind:** enhancement
- **What:** with several files attached to the message you are writing, any
  one of them can be taken off. Today `Backspace` at the start of the text
  takes off the last one only, so taking the second of three off means
  taking off two and adding one again, and a file added again goes to the
  end.
- **Why later:** asked for by the user on 2027-01-01, while trying M4.2b5
  (#816), whose brief leaves out a key that picks one of the attached files.
- **Proposal:** a click or tap on a file's row takes that file off, and the
  status bar names it, as after `Backspace`. This needs no new key and works
  from a phone.
- **To decide:**
  - The way to do it from the keyboard.
  - How to reach the files without a row, which the line above the rows
    only counts (past three files, or fewer on a short screen).
  - Whether `Ctrl+Z` puts back a file taken off by mistake, since a stray
    tap is easy on a phone; after `Backspace` it does not.
- **Done when:** a test takes off the first, a middle and the last of
  several files, and the others stay in order; the same can be done from
  the keyboard and for a file without a row; docs/GUIDE.md and the in-app
  help say how; a `handcheck/*.hc` scenario takes off the second of three.
