# A test runs code that reads the developer's own config or state folder (no XDG_CONFIG_HOME set)

- Prevented by: a TestMain in each package whose tests run commands, pointing the config and state folders at an empty one
- Status: open
