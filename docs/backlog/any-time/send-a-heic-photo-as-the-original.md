# Send a HEIC photo as the original

- **Kind:** enhancement
- **What:** a way to send a HEIC photo itself instead of the JPEG made of it,
  for someone who wants the full original: its quality, and its date, camera
  and location. Since M4.2b4 (#801) a HEIC photo is always converted when it
  can be; the original is offered only when the conversion fails. Until then,
  putting the photo in a zip file and sending that works, where the server
  takes one.
- **Proposal:** a choice made for one photo, not a setting, so that a location
  is never sent by a choice made long ago. For example an option of `/upload`,
  whose question says that the photo goes as it is and keeps its location. To
  decide with it: whether a dropped photo gets the choice too.
- **Why later:** low priority; the user (2026-12-31) waits for feedback from
  people who miss it.
- **Done when:** a HEIC photo can be sent byte for byte as it is on the disk;
  the question before it says that it keeps its location; without that choice
  it still goes as a JPEG; the guide says how.
