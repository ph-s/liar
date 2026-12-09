# With a coding agent

Your coding agent writes the mock, and you check what it wrote. liar gives the agent three things:
the skill, which tells it how a liar mock is written; a running mock; and tools to see what the
mock answered.

In Claude Code or Codex, [the liar plugin](with-the-plugin.md) does these steps for you: it has a
skill for each step from installing liar to serving the mock. This page shows the steps by hand,
for any agent.

## Start from your spec, if you have one

If the API has an OpenAPI spec, import it yourself before you ask the agent for anything:
`liar import` writes a mock of every operation ([From an OpenAPI spec](from-a-spec.md)). Commit
what it wrote. Then ask the agent to finish it: the import leaves what the spec cannot say to the
agent, and the diff shows its edits apart from the import
([Finishing an imported mock](guides/openapi.md)).

## Connect `liar mcp`

`liar mcp` serves the mock to the agent over MCP, the protocol coding agents use for tools. Most
MCP clients take a command and its arguments. Claude Code reads them from `.mcp.json` in the
project folder:

```json
{
  "mcpServers": {
    "liar": {
      "command": "liar",
      "args": ["mcp"]
    }
  }
}
```

In Claude Code, `claude mcp add` writes this entry for you, and keeps every other server in the
file. Run it in the project folder:

```sh
claude mcp add --scope project liar -- liar mcp
```

The project scope puts the server in `.mcp.json`, so everyone who opens the project gets it.
Without it, the server goes into your own Claude Code settings only.

Codex reads them from `.codex/config.toml` in the project folder, once you trust the project:

```toml
[mcp_servers.liar]
command = "liar"
args = ["mcp"]
```

`liar mcp` serves the mock in the folder the client starts it in, `liar.jsonnet` by default. The
file need not exist yet: `liar mcp` serves it as soon as the agent writes it, and reloads it on
every save.

The mock runs on a free port of your machine, so it never collides with another server. The
`routes` tool names its address, so ask the agent for it. To fix the port, add `"--port", "8080"`
to `args`. Any flag can also be set in the entry's `env`, as its
[variable](reference/commands.md#environment-variables).

In a headless session, allow liar's tools in your client's permissions before it starts. A client
that asks before each tool call otherwise denies every call.

## Give the agent the skill as a file

`liar mcp` sends the agent the skill when a session starts. An agent that does not use MCP, or
reads skills only from files, gets the same text from `liar export skill`, into the folder it
reads skills from:

```sh
liar export skill .claude/skills/liar
```

`.claude/skills/liar` is where Claude Code reads a project's skills; with no folder named, the skill
goes to `.agents/skills/liar`. An agent that reads the skill only once can read it from
`liar docs`.

## Ask for the mock

Name liar in the request, so the agent uses the skill and liar's commands rather than writing a
server of its own, and say what the API should do, as you would to a person. For example:

> Use liar to write a mock of our library API. GET /books lists the books, GET /books/{id}
> answers one or a 404, and POST /books creates one that the next GET /books includes. Start
> with two books.

That request is only an example. Describe your own API: its paths, what each answers, the errors
your code must handle, and the data a test needs to start from. The more your request says, the
less the agent guesses.

The agent writes the files and tries them with its tools. It starts no server of its own: the
mock belongs to `liar mcp`.

## Check what it wrote

What the agent writes depends on your request and on the agent, so this page does not show it.
Read it as you would any change, and try it:

- `liar routes` lists every route the mock serves.
- `liar serve` serves the same folder to `curl` or to your app.
- `liar test` runs the tests in `tests/`, if the agent wrote any.

When a request gets an answer you did not expect, ask the agent to read the `log` tool: it holds
each request the mock answered, and what it answered. [The tools](reference/commands.md#the-tools)
has the details, and [the tutorial](tutorial.md) explains each part of a mock by hand.
