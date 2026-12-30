# Writing style

Goal: text that a human can review completely in one sitting.

Binding for all new and changed text in this repository (wiki pages, docs,
decision records, changelog, log, commit messages), for humans and agents.
The rules in `AGENTS.md` stay in force. Where a template prescribes a page's
structure, the template wins. Do not rewrite existing text only to conform.

- Know the reader and what they will do with the text. Assume a competent reader.
- Write the shortest complete text. One page, one unit. State each fact once
  and link to it elsewhere (wikilink in wiki pages, full URL on GitHub).
- Keep a wiki page body to about 300 words. This is a guide, not a limit.
  Decision records may run longer. A template section may stay empty.
- When editing, change only what the change requires.
- Put the point first. No windup, no recap, no sentence that carries nothing.
- Be specific: names, numbers, examples. Write statements a reviewer can
  confirm or reject ("the export finishes within 5 seconds for 10,000 rows",
  not "the export is fast").
- On a trade-off, give a recommendation and the reason. State uncertainty once,
  where it applies.
- Never invent sources or facts. Mark unsourced claims `> [!assumption]`.
- Use plain words ("use", not "leverage"). One term per concept; the glossary
  is canonical. No inflated words such as "milestone" or "testament".
- Use active voice with a named actor.
- Form follows content: prose for reasoning, lists for parallel items, tables
  for comparisons. List as many items as exist.
- Punctuation: period, comma, colon, parentheses. No dashes or semicolons as
  sentence punctuation.
- Requirement and architecture pages state what is required, planned or known,
  and carry no opinion. Docs and rationales may carry one.

Instead of "It is not just a framework; it is a testament to modular design."
write "The framework enforces strict separation between domain models and
persistence layers."
