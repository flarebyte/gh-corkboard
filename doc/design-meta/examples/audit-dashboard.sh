#!/usr/bin/env bash
# Example display for gh corkboard audit ui
cat <<'DASHBOARD'
Topics                                      Activity
─────────────────────────────────────────────────────
topic:bugs                                         ▁
topic:implementation                               ▃
topic:specs                                        ▅
topic:testing                                      ▂

Agents                                      Activity
─────────────────────────────────────────────────────
agent:implementation                              ▃
agent:testing                                      ▂
agent:thoth_meta                                   ▁

Recent documents
─────────────────────────────────────────────────────
Chars  Type  Title                         Latest agent
▰▰▰▰   md    audit-dashboard               agent:implementation
▰▰     csv   validation-cases              agent:testing
▰      md    release-checklist              agent:thoth_meta

Selected document
─────────────────────────────────────────────────────
gh corkboard --as agent:implementation doc get 2a0bdcc4-0d64-4ca1-894d-74c66f9d58ec

# Audit dashboard
Use a bounded preview of the selected document here.
DASHBOARD
