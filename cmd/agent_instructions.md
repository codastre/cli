## Codastre: required for code search

You have the Codastre MCP tools. They search every indexed repo, not just this one.
These rules override your default search habits.

1. Before ANY code search (grep, rg, find, ls -R, or opening files to locate code),
   call Codastre first:
   - repo unknown, or the question spans services → CORPUS_SEARCH, then QUERY
   - inside a known repo → QUERY (pass repo_url)
   - callers, impact, Kafka/HTTP links → GRAPH
2. Use grep/rg/find only AFTER a Codastre call, and only to: match an exact literal
   string, read files Codastre returned, or search a repo Codastre doesn't index.
   State the reason in one line before running it.
3. If a Codastre call fails or returns nothing, show the error or empty result before
   falling back. Never fall back silently.
4. Keep QUERY snippets on (the default) whenever you will read the code. Use
   snippets=false only when the list of locations is the answer. Snippets come from
   your local clone: a hit marked "stale" differs from the indexed version, so treat
   it as a lead and re-read the file before quoting it.
5. If you called Codastre, end the answer with: "Codastre calls: <list>". If you
   didn't, don't add the line.

For tips, load the codastre-search and codastre-graph-navigation skills.
