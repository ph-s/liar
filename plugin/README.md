# The liar plugin

Skills that run liar's own commands, so a mock written with them is the mock you would get by
hand. The plugin holds no copy of liar and adds nothing to it. It works in Claude Code and in
Codex.

Install it in Claude Code:

```text
/plugin marketplace add ph-s/liar
/plugin install liar@liar
```

Install it in Codex:

```sh
codex plugin marketplace add ph-s/liar
codex plugin add liar@liar
```

| skill | what it does |
|---|---|
| `install` | installs liar with Go, or finds that Docker's image is enough |
| `init` | starts a mock from one of liar's examples |
| `import` | writes a mock from an OpenAPI spec, keeps the spec in `spec/`, and writes a README with a changelog |
| `update` | takes in a new version of the spec, keeps your edits, and adds the version to the changelog |
| `check` | runs `liar check`, `liar test` and `liar test --coverage` over every mock |
| `local` | serves a mock from the binary for your app or your tests |
| `container` | writes an image of the mock for each version of its spec, and a compose service that loads it |

In Claude Code, run a skill as `/liar:import`. In Codex, type `$` and pick the skill.

[With the liar plugin](https://liar.ph-s.ch/docs/with-the-plugin.html) in the docs shows them in use.
