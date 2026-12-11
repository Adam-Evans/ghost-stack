@AGENTS.md

## Claude Code specifics

- Skills in `.claude/skills/`: `htmx-guidance` (htmx 4 reference, vendored from htmx v4.0.2's own `dist/skills`)
  and `ghost-feature` (add a feature end to end).
- Subagent `ghost-reviewer` (`.claude/agents/`) checks a diff against the rules above. Use it before merging.
- `.claude/settings.json` pre-approves the read-only and build commands this repo uses.
