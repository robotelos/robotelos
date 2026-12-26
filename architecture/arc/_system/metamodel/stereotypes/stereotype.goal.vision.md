---
type: metamodel
construct: stereotype
name: vision
extends: goal
fields: []
rules:
  - "exactly one vision per wiki"
anchors: []
---

# Stereotype: vision

The overarching narrative of the system: the one roof all objectives hang
under. Exactly one per wiki. Objectives point to it with `parent:`; the vision
itself has no parent.

## Writing a vision

- The vision follows the Geoffrey Moore format: for a target group with a
  need, the system is a category that brings a key benefit. The template's
  placeholders say how to fill it, including when to drop the contrast clause.
