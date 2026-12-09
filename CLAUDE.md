# CLAUDE.md

This repository's research and engineering rules live in `AGENTS.md`. They apply to Claude Code sessions in full.

@AGENTS.md

## Sprint tickets and data capture

Planned work is tracked in Zoho Sprints, project **ALAN** (item prefix `ALN`), with goals in Zoho Projects (`TH-7`). Jake is running an experiment on agent estimation and delivery. When your work belongs to an `ALN` ticket, add item comments with these exact headers at these times. The project description in Zoho Sprints has the full protocol.

| When | Header | What it records |
| --- | --- | --- |
| The ticket is estimated or re-estimated, before work starts | `[DATA:ESTIMATE]` | The original ticket specification, the commit SHA of each repository at estimation time, the estimating model's name and version, the time estimate and the reasoning behind it |
| You pick the ticket up | `[DATA:START]` | Your model's name and version, the commit SHAs at start, the start time, and whether the description changed since estimation |
| You hand the work over for acceptance | `[DATA:COMPLETION]` | Actual elapsed time, inference spend (or "not observable"), each human intervention, and any rework and why |
| The ticket is closed | `[DATA:ACCEPTANCE]` | Evidence for acceptance (PR links and merge SHAs, CI runs, test or qualification output) and who accepted it |

Never edit or delete an earlier `DATA` comment. Add `[DATA:CORRECTION]` instead, or `[DATA:SPEC-CHANGE]` with the old description pasted in before you change it. A ticket missing any of the four is not done.
