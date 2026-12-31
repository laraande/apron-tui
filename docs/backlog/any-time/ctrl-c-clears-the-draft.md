# Ctrl+C clears the draft before it quits

- **Kind:** enhancement
- **What:** with text in the input, `Ctrl+C` clears all of it instead of
  quitting, as in a shell or Claude Code; with an empty input it quits as
  now. Today no single key clears a draft of several lines (`Ctrl+U` and
  `Backspace` take turns, line by line; `Ctrl+Z` works only right after a
  paste), and someone with the habit loses more than the draft: `Ctrl+C`
  quits at once, without a question, and every room's draft goes with it.
- **Why later:** asked for by the user on 2026-12-31, not scheduled. It
  changes a rule of docs/DESIGN.md §8.2, "`Ctrl+C` is always 'quit'", so
  the details below are to be agreed in a brief first.
- **Proposal:**
  - In the input with text: the text goes as one step, and the status bar
    says `draft cleared · Ctrl+Z puts it back`. A reply, an edit or a
    thread's title stays open with its text cleared; `Esc` still cancels
    it.
  - In an empty input: quits, with today's question when messages are
    unsent or a file is being written. A `Ctrl+C` within about a second of
    one that cleared does nothing, so that the key held down or pressed
    twice doesn't quit.
  - Outside the input: quits, but asks first when any room has a draft.
    `/quit` asks then too.
  - Today's exceptions stay: at a yes/no question and in your editor,
    `Ctrl+C` does what it does now.
- **To decide:** whether `Ctrl+C` also takes off an attached file, and
  whether an empty input asks too when another room has a draft.
- **Done when:** a test covers each case above; `Ctrl+Z` brings the
  cleared text back; the rule in DESIGN, the tables in docs/KEYS.md and
  docs/GUIDE.md, and the in-app help say the same; a `handcheck/*.hc`
  scenario clears a pasted draft of several lines and then quits.
