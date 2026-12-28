# Membership changes as rows in the pane

- **Kind:** feature
- **What:** a row in the room when someone joins, leaves, is added
  (`/invite`) or is removed (`/remove`): the membership records of
  `room_update` (spec 4.2.2), drawn as notice-like rows (`bob joined`,
  `Ada added carol`).
- **Why later:** the store keeps memberships but the pane draws none
  (join entries get no row, slice M3.1d3; the M3.2 mockup draws none);
  a busy room's joins can drown its messages, so whether to show them,
  fold them or show them only for small rooms is the user's to decide.
- **Done when:** membership records show as rows in the agreed form,
  from history and live, with goldens, a hand-check scenario and a
  hostile-data test over the names.
