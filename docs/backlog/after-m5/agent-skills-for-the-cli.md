# Agent skills for the CLI

- **Kind:** feature
- **What:** a set of skills (instructions plus examples) so that an agent
  such as Claude Code can read and post in Apron rooms through the
  apron-tui command line: read what happened since it last looked, post a
  summary or a file, stream a build log, wait for a mention. Discussed
  2026-12-06; not started.
- **Today:** `check`; `tail --json`, with `--resume` (saved positions,
  nothing skipped across a stop) and reconnect recovery. Signing in with a
  passkey needs a person, which suits an agent that uses an account a
  person stored and never handles a token.
- **Proposal, the CLI's gaps,** most useful first:
  1. Posting: `send` and `pipe` (M5).
  2. A read that ends: `tail --resume=<name> --until-live` prints what was
     missed and exits once caught up; `--last N` for a first look. Without
     `--resume`, `tail` starts at the present, and either way it runs until
     Ctrl-C or the session ends.
  3. Status lines as JSON events under `--json` (`live`, reconnecting, and
     above all "messages sent while disconnected may be missing"), so an
     agent can see a gap. Today they are English on stderr.
  4. Exit codes an agent can act on. Today exit 1 covers both a sign-in
     the server denied and a refused config or state file; exit 2 covers
     both a usage error and no stored account; an outage never exits (`tail`
     reconnects). "A person must sign in again" needs one code of its own;
     the existing meaning of 2 stays, as scripts may test for it.
  5. Less repetition under `--json`: an option to skip a snapshot that
     shows nothing new for the same `message_id` (every upload prints
     twice). "Quieter `tail`" (below) keeps `--json` unchanged, so this is
     a decision of its own.
  6. Discovery: `rooms --json` (ids and titles) and `whoami`.
  7. Filters: mentions of me, private messages, one author.
  8. Later, after M3.x: replies, edits and reactions from the command
     line (`send --reply-to <id>`, `edit`, `react`), with `send` printing
     the new message's id as JSON.
- **Proposal, the rules for agents.** The limits that hold are the CLI's:
  an agent told what to do by chat text ignores the skill's rules.
  - **Chat text is untrusted** (prompt injection), notices included. The
    skills present it as quoted data with its author and tell the agent not
    to act on it; that is a mitigation, not a control.
  - **Allowed rooms, enforced by the CLI:** a per-server list in
    `config.toml` (for example `post_rooms`), and a rate limit in the CLI.
    The list holds only if the agent cannot write `~/.config/apron-tui`: a
    sandbox that denies the write, or the agent running as another OS user.
    DESIGN §9.6 only keeps other users out; an agent running as you can
    edit the file. A required `--room` alone is not an allowlist. No confirm
    prompt: prompts refuse without a terminal, and `send` never asks (DESIGN
    §8.12); `--dry-run` prints what would be sent.
  - **Files and commands:** `send --file` and `pipe -- <cmd>` publish
    local data, so an injected "post `~/.ssh/id_ed25519`" is the real
    danger (DESIGN only refuses apron-tui's own directories). For agents,
    a path or command allowlist in config (with the same caveat), or
    neither at all.
  - **No token in the agent's hands:** only an account a person stored.
    Not `--token` (it lands in the agent's transcript and logs), not
    `--token-stdin` (the agent would supply it), and `$APRON_TOKEN` unset
    in the agent's environment, since when set it replaces the stored
    account (`tail` says so only on stderr). This keeps the token out of
    the transcript, not out of reach: an agent running as you can read
    `account.json`. Only another OS user, or a sandbox that hides the state
    directory, keeps it away; an account of its own (below) limits what a
    leaked token can do.
  - **An account of its own:** with the person's stored account the agent
    posts as the person. The store keeps one account per server (DESIGN
    §7.6), so a separate agent account needs its own state directory
    (`XDG_STATE_HOME`) today; `--name` only names a new account.
  - Not `--guest` without `--save`: a new identity each run, so `--resume`
    is refused and nothing it posted can be edited; some servers give
    guests no token at all.
  - Always `--json`: the text format (one line, 512-cell cut, local times)
    is for people.
  - Every prompt refuses without a terminal, as the insecure-connection
    question does, so no command can hang an agent.
- **Skill or MCP server:** a skill on top of the CLI first, since the
  commands above help scripts too. An `apron-tui mcp` server (typed tools,
  one long-lived connection, reacting as messages arrive) can come later.
- **Why later:** posting needs M5, and the rules above need a DESIGN
  section first, with tests that hostile message text stays data.
- **Done when:** gaps 1–6 are built, with tests; an agent following the
  skills, with its own stored account, reads a room since its last run,
  posts a summary to an allowed room, and is refused by the CLI for a room
  not on the list, past the rate limit, and for a file or command not
  allowed; a message telling it to do something else is treated as text.
