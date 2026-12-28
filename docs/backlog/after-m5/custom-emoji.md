# Custom emoji

- **Kind:** feature
- **What:** `ext:emoji` gives a server its own emoji: images named
  `:name:`, listed in a catalog at a URL. apron-tui shows such a key as
  its text, in messages and in reactions. Of these keys the `+` picker
  offers only those the message already has.
- **Proposal:** first the names without pictures: fetch the catalog when
  it is first needed, under the rules for picture previews (DESIGN §9.5,
  with a size limit), and offer its keys in the picker's `:` search and
  in completion. Then, if wanted, the images, where the terminal can
  draw them. The user decides whether they are worth it at one row high.
- **Why later:** the text form is readable, and it brings a new fetch.
  aprond lists the extension when it has a catalog. Found in the review
  of the spec's extensions (2026-12-28).
- **Done when:** a key of the catalog can be found and sent as a
  reaction and in a text; a hidden key is not offered; a catalog that is
  too large, broken or at an address we do not allow leaves everything
  as now.
