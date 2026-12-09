# The liar agent skill

`skill/` teaches an AI coding agent to drive [liar](../README.md), a mock API server
configured in Jsonnet. liar does two jobs in an agent's own development loop: faking a
dependency the code it is writing needs and does not have, and reading back what that code
actually sent. It is written for a model to read, not for you: if you are a person wanting to
learn liar, the [documentation site](https://liar.ph-s.ch/docs/) is the one to read instead.

## What is in here

```text
skill/
  README.md            this file
  SKILL.md             the checklist: what an agent needs on every turn
  reference/router.md  the liar file's full shape: fetched once, not carried every turn
  reference/builtins.md every member of each built-in library
  reference/import.md  the order to take an imported spec to every element covered
  skill.go             not part of the skill: how the liar binary embeds SKILL.md and reference/
  skill_test.go        and what it holds that embed to
```

`SKILL.md` is the per-turn checklist for both jobs, held to a word budget by `skill_test.go`:
every session reads all of it first, so growing it is a deliberate edit to that constant. Over MCP it sits in an agent's context every
turn, so it names what it does not carry rather than inlining it: `reference/router.md` is the
liar file's shape (the envelope, everything on `req`, testing a route with `liar eval`, the
Jsonnet habits from other languages that fail here). An agent needs that detail once, while it
writes a first route, and not on every turn after. `SKILL.md` keeps a *Gotchas* list of the
traps agents fell into in practice (a path parameter compared as a number, `std.sort`'s key
function, a missing field read as if it were `null`, liar's own error
answers), beside the errors they give, because an agent that never fetches the topic still needs
them. `liar docs router` and the
MCP `docs` tool fetch it; `liar docs` with no topic and `liar mcp`'s instructions still send only
`SKILL.md`.

## Installing it

`liar export skill` writes `SKILL.md` and `reference/` into `.agents/skills/liar/`, and
`liar export skill <dir>` into another folder if your agent loads skills from somewhere else. There
is nothing to build: it is plain markdown, and every command it shows assumes `liar` is already
on the agent's `PATH`. `skill.go` only embeds these files into the binary; an agent runtime has no
use for it.

**Copying it is usually unnecessary.** The binary ships `SKILL.md` itself: `liar mcp` sends it as
its instructions when an MCP session starts, after a few lines naming that session's mock and
where it is served, and `liar docs` prints it for an agent with a shell and no MCP client. Both read the one copy embedded from this directory, so there is no second
copy to keep in step by hand.

**The cost of a copy is that it is a snapshot.** `liar export skill` writes a `VERSION` file beside
`SKILL.md` holding what `liar version` printed, so you can compare the two. liar never reads it
back, and nothing detects an agent holding a copy older than the binary it is actually driving.
Running `liar export skill` again replaces the copy; `liar docs` always prints the skill the binary
on `PATH` was built with. If a command's `--help` output disagrees with something the skill says, the
binary is right. `SKILL.md` opens by telling an agent exactly that, and it is worth restating
here.

## How this is kept true

Every command, flag, and built-in library member (`api.*`, `errors.*`) that these files name is
checked against the real, built `liar` binary, not assumed, and every runnable block is actually
run in a scratch directory and its output compared byte for byte with what the file shows. That is
the same check this repository runs on its own documentation site, pointed at this directory
instead:

```sh
./systest/docs.sh skill/SKILL.md skill/reference/router.md skill/reference/builtins.md skill/reference/import.md skill/README.md
```

It needs nothing beyond `bash`, `awk`, `sed`, `diff`, `curl`, `jq`, and a `liar` binary on `PATH` (or
`LIAR=/path/to/liar`). It is part of this repository's own `just systest`, so a change to the CLI
that breaks a claim in here fails that run the same way it fails the documentation site's.

The runner finds those blocks by the `<!-- liar:... -->` comments above them, and those comments
are the runner's, not the document's. `skill.go` strips them out of what it embeds, so an agent is
never handed the scaffolding: `liar docs` prints the document and nothing else, and a directory
named in a `liar:root` marker is not asserted to an agent as a place that exists. `skill_test.go`
holds that strip to removing the markers and nothing else, and holds the frontmatter to the
Agent Skills format's limits (agentskills.io). Write the markers as the other pages
do and this takes care of itself.

If you are editing these files, run that command before trusting anything you wrote.
