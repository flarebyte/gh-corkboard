#!/usr/bin/env bash
# Example display for gh corkboard audit ui
cat <<'DASHBOARD'
Topics (name · activity)
─────────────────────────────────────────────────────
 bugs ▁   implementation ▃   specs ▅   testing ▂

Agents (name · activity)
─────────────────────────────────────────────────────
 implementation ▃   testing ▂   thoth_meta ▁

Recent documents
─────────────────────────────────────────────────────
Chars  Count  Type  Title                 Scope              Latest agent
▰▰▰▰   ▃      md    audit-dashboard       topic:implementation agent:implementation
▰▰     ▂      csv   validation-cases      topic:testing       agent:testing
▰      ▁      md    release-checklist    topic:release       agent:thoth_meta

Selected document
─────────────────────────────────────────────────────
gh corkboard --as agent:implementation doc get 2a0bdcc4-0d64-4ca1-894d-74c66f9d58ec
id: 2a0bdcc4-0d64-4ca1-894d-74c66f9d58ec
name: audit-dashboard
format: md
schemaId: milestone-spec
scope: topic:implementation
status: active
assignee: agent:implementation

······················································

# Audit dashboard
Use a bounded preview of the selected document here.
DASHBOARD
