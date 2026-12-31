# The reason in a narrow `Try again` of a HEIC photo (the user decides)

- **Kind:** enhancement
- **What:** when a `Try again` of a HEIC photo that can't be converted may
  already be sent, and the bar is too narrow for the question with the file's
  name, it goes straight to `may be sent; send again? y/N`, without the
  reason, also where `<why>; may be sent; send again? y/N` would fit.
- **Proposal:** show `<why>; may be sent; send again? y/N` while it fits
  (recommended: it says both), or keep it as it is.
- **Why later:** the brief of M4.2b4 names no words for it, and the user
  settles what shows.
- **Done when:** the user has decided, and a test shows the words at a width
  where they fit.
