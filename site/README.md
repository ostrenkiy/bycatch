# The website

One page for bycatch.ai (#141). The workflow [site](../.github/workflows/site.yml) puts this folder on GitHub Pages when it changes on main.

**To put it online the first time**, the owner of the repository does this once:

1. Settings, Pages: choose "GitHub Actions" as the source, and type the domain under "Custom domain". The domain comes here before the
   records below exist, so that nobody else can take it on GitHub meanwhile.
2. At the domain provider: four A records for `@` with 185.199.108.153, 185.199.109.153, 185.199.110.153 and 185.199.111.153, in place of
   the provider's own parking record, and a CNAME `www` to `ostrenkiy.github.io`. GoDaddy brings a `www` that points to `@`: edit
   that one, because GitHub has trouble with HTTPS while it stays. Other records stay as they are.
3. Actions, site, "Run workflow" on main; or merge the next change of this folder.
4. Settings, Pages: tick "Enforce HTTPS" once GitHub offers it.

Until step 1 is done, a change on main starts the workflow but skips its work.

To look at it, open `index.html` in a browser, or serve this folder: `python3 -m http.server --directory site`.

- **No build step.** The folder is what goes online, except this file.
- **Nothing from elsewhere.** No trackers, no cookies, and the typefaces lie in `fonts/`, so that no other company sees who visits. They
  hold only the characters the page needs, ◆ and ◇ included (◈ is drawn, because they lack it); their licences lie beside them.
- **It names a tool only if a real note has arrived there** (#139): GitHub, Linear, Jira, Notion and files.
- `net.js` draws the net here and in the pictures of [brand/](../brand/README.md). `icon.svg` and `link-preview.png` are copies from there.
- Without scripts the text and the guide are still there. With motion switched off the net stands still.
