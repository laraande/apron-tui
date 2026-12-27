# fix-mention-inside-escape: a mention that is not drawn still pings

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A mention typed inside a
reference-spelled escape rings unseen". Found by the second code review of
fix-charref-escape-markdown (2026-12-20), by reading the code; not seen in
use. Severity: low. The user lifted the hold on low bugs for it
(2026-12-26).

The pane draws an escape sequence of a markdown message as one `␛`, also
one spelled with character references (`&#27;]0;title&#7;`;
docs/DESIGN.md §9.1, N173). The composer's scan (`scanMentions`,
`internal/ui/mention.go`) reads A.3 tokens and knows nothing of escapes.
So for `x &#27;]0;@bob&#7; y` the input draws `@bob` as a mention and
`sentMentions` puts `bob` in `body.mentions`: bob is pinged by a message
that is drawn `x ␛ y`. A save of an edit does the same.

A sequence with no terminator runs to the end of its line, so
``use `&#27;]0;title` to set it, @bob`` is drawn ``use `␛`` and pings bob
too.

The input holds no raw ESC or C1 character (typed and pasted text is
cleaned, and an edit's load takes escapes out, N177), so only the reference
forms can be typed.

## Reproducing test

Both are in `internal/ui/mention_escape_test.go` and fail at the brief
commit.

`TestN202_HiddenMentionNotSent` sends 16 texts as messages and compares the
highlighted tokens and the mentions sent:

```
OSC: highlighted at [10], want []
OSC: sent ["bob"], want []
```

Its nine hidden cases fail. The other seven pass at the brief commit and
hold what must not change; each reaches the new code, as its text holds a
control reference. Two of them (over `render.MaxMarkdownBytes`, and too many
table cells) hold a whole sequence that the pane draws as written (N75), so
they fail if the fix leaves out the test of whether the text is parsed.

`TestN202_EditHiddenMentionNotSent` edits a message that holds `@bob` in a
sequence and `@cy` outside it, and wants a save that mentions `cy` alone.

The builder may tighten the tests, never weaken them.

## Intended behavior

- **F1** In a message (a `//...` line and an edit too), a token whose `@`
  lies inside an escape sequence, as `escapeSpans` (`internal/render`) finds
  them in the text sent, is not in `body.mentions` (the user, 2026-12-26:
  every hidden one, a sequence with no terminator included). The same ID in
  a token outside every sequence is still sent.
- **F2** The input draws such a token plain, in the text's own style. What
  is highlighted is what is sent: one scan gives both, as today.
- **F3** Text that the pane draws as written hides nothing, so all its
  tokens count, as today: over `render.MaxMarkdownBytes`, or with too many
  table cells (N75). `parseAsMarkdown` decides, not a copy of its rule.
- **F4** The rule only takes tokens away. `&#27;[1m@bob` has none today (the
  `@` follows the letter `m`, A.3) and still has none, though the pane draws
  `␛@bob`.
- **F5** A line sent to the server as a command carries and highlights every
  token, as today (N167; the user, 2026-12-26): it pings no one, and one
  left out can make the command act on the wrong user.
- **F6** The scan stays linear in the text, and a draw still scans nothing
  (the mention cache).
- **F7** NOTES.md gets N202 (ours): does an `@id` that apron-tui's own
  drawing hides in an escape count as a mention? Spec 3.5.5 treats only the
  users in `mentions` as mentioned and says the text "usually" shows each.
  Interim: no. Cost: another client may draw the `@id`, and that user is not
  pinged; one picked in the `@` list inside a sequence is not sent either,
  and the plain token shows it.

## Code

- `internal/render/escapes.go`: one exported helper that gives the escape
  sequences the pane takes out of a text as rune ranges, none when the text
  is not parsed as markdown (F3); it calls `escapeSpans`, which gives bytes.
- `internal/ui/mention.go`: the scan of a message's tokens skips those that
  start in such a range (F1, F2, F6); a command's does not (F5).
- `docs/DESIGN.md` §8.8: the mention rule and the highlight say F1, F3, F5.
- `docs/GUIDE.md`, "Completing a person: `@`": one sentence, that an `@id`
  inside an escape drawn as `␛` stays plain and pings no one.
- `NOTES.md`: N202, its Tracker row, and a pointer to it in N173.
- `docs/BACKLOG.md`: the entry is removed.
- Tests: the reproducing tests; the work bound (C5); a fuzz check (C6).
- `handcheck/fix-mention-inside-escape.hc`: the C8 scenario.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN202_HiddenMentionNotSent` and `TestN202_EditHiddenMentionNotSent` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The highlighted tokens are the ones sent, over random drafts: `TestMentionsHighlightIsSent` gains `&#27;]0;`, `&#7;`, `&#27;[` and a backslash in its alphabet, and passes | F1, F2 | test |
| C3 | Text drawn as written keeps all its tokens: the two N75 cases of the reproducing test pass, and fail when the helper skips the `parseAsMarkdown` test | F3, F4 | test |
| C4 | N167: `/kick &#27;]0;@bob&#7; @cy` sends and highlights both; `TestN167_CommandSendsEveryToken` passes unchanged | F5 | test |
| C5 | Work bound: a draft of many sequences and tokens costs steps in proportion to its length (counts, not time); `TestMentionScanLinear` and `TestMentionScanBound` pass unchanged | F6 | test |
| C6 | Fuzz: for any text the helper's ranges are in order, apart and inside the text in runes, and each token of a message kept starts outside them all | F1 | test |
| C7 | N166, N147, N148, N21: their tests in `internal/ui/mention_test.go` pass unchanged | F1 | test |
| C8 | Typed in rex, not sent: in `x &#27;]0;@bob&#7; @cy ok`, `@cy` is cyan; sent, it is drawn `x ␛ @cy ok` with `@cy` cyan and no `@bob` | F1, F2 | hc fix-mention-inside-escape.hc |
| C9 | By hand in rex against a local aprond, after the UI is up, in a room with bob: type `x &#27;]0;@bob&#7; y` and look at the input before Enter: `@bob` is in the plain text color, not cyan and bold | F2 | by-hand |
| C10 | NOTES.md has N202 and its Tracker row, which name both tests | F7 | notes N202 |
| C11 | docs/DESIGN.md §8.8 and docs/GUIDE.md say what the Code section says | F1, F3, F5 | design |

## Out of scope

- The `@` list still opens and completes inside a sequence.
- `#room` tokens in a sequence: they ping no one.
- A code span still hides no token (N166).
- What the pane draws, and which sequences it takes out (N173).
- An incoming message whose sender lists a user the text does not show: the
  spec allows it.

## Stop and ask

- A test or golden that is on main has to change, other than the alphabet of
  C2.
- The drawn text of any message changes.
- A command line would lose a token.
