# Named steps in four long functions

- **Kind:** chore
- **What:** from the 2026-12-10 repo health review (#5): four functions
  long because decisions piled up, not because the spec branches. Give
  each named steps at the occasion named beside it ("when it is next
  changed" did not hold: `prefsRows` changed in #296 and #370, `table`
  in #418, without the split):
  - `(*Shell).prefsRows` (prefs.go, cognitive complexity 103): the
    `setting` closure a method, and the file and change lines at the
    top one step; with "Change settings on the Preferences screen (the
    user decides)" (above), and not before.
  - `(*mdRenderer).table` (markdown.go, 57): done 2026-12-24, in its
    own PR: `tableCells`, `tableRows` (the narrow fallback) and
    `tableGrid`.
  - `(*Shell).roomEvent` (rooms.go, 63): done in M2.4d, the long cases
    (`RoomsListed`, `SignedIn`, `StateChanged`) a method each; since
    `(*Shell).event` became one switch (2026-12-15), they are its
    `rooms…` steps in rooms.go and `roomEvent` is gone.
  - `(*Store).applyDelivery` (room.go, 56): the members block moved to
    `applyMembers`; with M4's member list.
- **Why later:** `prefsRows` and `applyDelivery` are due with the
  change that reshapes them, so the refactor is reviewed with a reason
  to read the code.
- **Done when:** each of the four is split, its goldens or property
  tests unchanged; the item goes when the last one is.
