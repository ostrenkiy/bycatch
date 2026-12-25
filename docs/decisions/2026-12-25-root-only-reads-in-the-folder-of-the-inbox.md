# Root only reads in the folder of the inbox

2026-12-25 · Owner: ostrenkiy

An automated review named three gaps in the self-update (issue 108). All three were real. Chosen by Claude
while fixing them:

- **Whatever `server-update.sh` changes in the data directory, it changes with the rights of the server's user.**
  That user can put a link there, and root would follow it out of the folder. In a test with a process of that user
  that swapped the folder all the time, the old script wrote outside in 23 of 25 runs, and the new one in none. The
  systemd unit of the guide leaves no such process behind, so this is a second wall. Whoever keeps
  swapping can still stop the script from going back.
- **What is set aside is copied and then taken out,** and no longer moved. It needs the space twice for a moment.
- **The name `update-asked` is reserved for the file, and the file keeps its name.** A name that no project can have
  would be cleaner, but the systemd unit on a running server watches the old one, and changing a unit needs a login.
- **The workflow says "no answer" and not why.** What curl says names the server without `https://`, and GitHub hides
  a secret only where it stands as a whole. The log of the one run before this was searched: the name is not in it.
