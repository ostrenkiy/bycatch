# The inbox stays in SQLite, one file for each project

2026-12-25 · Owner: ostrenkiy

Aleksandr asked whether a database is needed and chose this on 25 December 2026, after a check of the architecture. The inbox is a SQLite file already, on a computer and on a server; Markdown files are one of the homes an item can go to, and not the store. Killing the server three times during writes lost none of 9,957 confirmed notes, and opening and listing an inbox of 10,000 notes took 2 ms on a cloud machine. People install nothing for it, and accounts on a hosted server can be kept apart as folders. Postgres would be a second service for everybody who runs a server. It is worth another look when one server machine is no longer enough, or a team needs work without any pause. The check and its five fixes: https://claude.ai/artifact/V3KmbKw99xM8XkDLSv9KwK
