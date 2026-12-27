# fix-image-label-mention: a mention beside a link with an image label

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "A link whose label is an image misjudges a
mention beside it". A listed `@bob` right beside such a link, with no
space between, is drawn plain although the drawn text has it apart. With
`U` for `https://chat.example`, here and below: `@bob[![U](i.png)](U)` is
drawn `@bob[image: U] <i.png> <U>`.

To apply the token rule across markdown elements, `edge`
(`internal/render/markdown.go`) needs the character a link starts or ends
with, and for that whether its label is its URL (`linkForm`). It reads the
label from `label`, a walk of its own beside `inlines`, which leaves two
kinds of node out:

- an image's `[image: `, `]` and `<url>`: the alt alone is compared with
  the URL, so a mention that stands apart is drawn plain;
- an autolink (`<U>`, `<a@b.example>`): the label reads as empty, so a
  mention that the autolink's text runs into is styled. `@bob[<U>](U)` is
  drawn `@bobU` with `@bob` in the mention style, while `@bob[U](U)`,
  drawn the same, styles none (docs/DESIGN.md §4.3 and
  `TestMentionAcrossInlines`).

The second half was found while writing this brief, by probes; it has the
same cause and the same fix. Severity: low, a style in rare markdown
shapes. Not seen in use. The user lifted the hold on low bugs for this one
on 2026-12-26.

## Reproducing test

`TestMentionBesideLinkLabel` (`internal/render/mention_label_test.go`)
fails at the brief commit, for example:

```
"@bob[![U](i.png)](U)": got [], want ["@bob"]
"@bob[<U>](U)": got ["@bob"], want []
```

(Shortened here.) Each case checks the drawn text too, which is right
today and must not change. Two cases pass already and stay as guards:
`@bob` before a label of a text and an image, and `@bob` after the link
with the label `<https://web.chat.example>`. The builder may tighten the
test, never weaken it.

## Intended behavior

- **F1** A mention beside a link is judged on the characters the link
  draws, whatever its label holds: an image counts as
  `[image: alt] <url>`, an autolink as its URL or address. So the label
  that `edge` compares with the URL is what `inline` draws, kept
  (`kept(r.inlines(n, attrLink))`), with no second walk beside it.
- **F2** Reading a label that way changes nothing else: it lists no link
  and no room, asks for no name (`Mentions.Info`, `Mentions.Room`), and
  leaves `r.prev` as it was. The drawn text of every message stays, except
  where F1 changes whether a mention or a room beside such a link is read
  as one: it then gains or loses its name, its `[≈]` mark or the room's
  title, as beside any other link (docs/DESIGN.md §4.3; the user's
  decision, 2026-12-26).
- **F3** The work stays linear in the number of links in a row. A label
  read for its edge doesn't look at what stands beside it: `inlines` calls
  `around`, which calls `edge` on the link before, which would read that
  link's label, and so on to the first. Tried while writing this brief:
  1000 copies of `[a](u)` took 360 ms that way against 2.5 ms today, and
  2.4 ms again with `around` skipped when there is no mention to look for
  (`r.o.men` nil, as it is while a label is read).

## Code

- `internal/render/markdown.go`: `label` and its comment, `inlines` (F3).
- `docs/BACKLOG.md`: the entry goes.
- `docs/DESIGN.md` §4.3 already says that a link counts as what it draws:
  no change expected.
- `handcheck/fix-image-label-mention.hc`: new, for C5.
- Tests: the reproducing test and those of the checklist. No other test is
  expected to change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMentionBesideLinkLabel` fails at the brief commit and passes at HEAD, not weakened | Reproducing test, F1 | test |
| C2 | With a link beside a mention, whose label holds a URL, a `#room_id` and a listed mention: `Links` gives each once and in the same order as without the mention beside it, `Written` has the same IDs, and `Info` is asked once per ID | F2 | test |
| C3 | A combining mark right after such a link, and one at the start of its label after a letter before it, are drawn as at the brief's base (`r.prev` is kept) | F2 | test |
| C4 | Hostile data: twice as many links in a row allocate at most about twice the bytes (the way of `TestMarkdownEscapeSpansOnePass`, with `Body`, a message with a listed mention, and a text under any size at which markdown is drawn as plain text), for `[a](u)`, `[@bob](u)`, `[b![a](i)](u)` and `[b<U>](u)`; it fails with `around` called while a label is read | F3 | test |
| C5 | Typed in the client, in a room with `bob` in it: `@bob` right before a link whose label is an image with the link's URL as its alt: `@bob` is cyan, and the text is drawn as `[image: …]`, the image's URL and the link's URL | F1 | hc fix-image-label-mention.hc |
| C6 | The BACKLOG entry is gone, and no other text there or in DESIGN names the old walk | F1 | design |

## Out of scope

- What a link, an image or an autolink draws.
- Which IDs the composer puts in `body.mentions` (`sentMentions`): it
  reads the typed text, not the drawn one.
- Images nested deep in each other's alt text: their cost is more than
  linear today, for the drawing itself.

## Stop and ask

- A test or golden that is on main has to change.
- The drawn text of any message changes, other than the name, the `[≈]`
  mark and the room title of F2.
