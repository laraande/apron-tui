# Skin tones for reactions

- **Kind:** feature
- **What:** the reaction picker (`+`, M3.6a2) offers each emoji in its
  default yellow form only: a hand or a person can't be sent in a skin
  tone, unless the message already has that reaction (the `:` search
  lists it, M3.6a3), and nothing keeps the tone you prefer. A reaction
  that another client sent with a tone is drawn as it came, and counts
  as its own emoji beside the plain one (spec 4.7 compares emojis
  without U+FE0F only).
- **Proposal:** a preferred tone in Preferences, none at first, that the
  picker puts on the emojis that take one; gemoji's table marks them
  (`skin_tones` in `internal/ui/gemoji/emoji.json`). First check what
  apron-web does, and how each terminal draws the joined forms.
- **Why later:** left out of M3.6 when its slices were agreed (the user,
  2026-12-20): the picker is whole without it, and the `:` search
  (M3.6a3), which would share the setting, comes first.
- **Done when:** with a tone chosen, a pick sends the emoji in that tone
  and the picker draws and marks it so; one without tones is sent as
  before; tests cover both, and the marks where my set holds the plain
  form.
