# A build's default version ("dev", no -X main.version) is read as a developer build, though users' own builds carry it too

- Prevented by: a review line: where the version picks a behavior, the build info's module version is the fallback
- Status: open
