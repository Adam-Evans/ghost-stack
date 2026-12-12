# CMS

An optional content system for public pages, built into the app: no hosted service, no SDK, and no HTML from
editors. The [spec on #43](https://github.com/Adam-Evans/ghost-stack/issues/43) holds the decisions behind it.

**Status:** the core (storage, revisions, publishing) is in `internal/cms`. The editor, public pages and image
uploads come in #49–#51.

## How a page is stored

- **A page is a list of revisions.** Every save adds one; none is ever changed (a database trigger refuses
  updates). Publishing points the page at one revision; Restore copies an old one into a new revision, so
  history is never rewritten.
- **One layout, worded per language.** A page's blocks are shared; each piece of text holds a value per
  language (`cms.Text`). Languages are the site's catalogues, English first.
- **A language goes live only when it's complete.** Publishing lists, in `cms_live`, every language whose
  required fields all have wording. Others return 404 and are left out of language links. A field is required
  when its block type says so, or when the default language has wording for it. The default language must be
  complete to publish at all.
- **Saves can't overwrite each other.** A save names the revision it was edited from; if someone saved since,
  nothing is saved and `*cms.ConflictError` carries their revision.
- **Each language has its own slug** (`/en/about`, `/es/sobre-nosotros`): lower-case letters, digits and
  single hyphens. A slug can be live on only one page, and the app's own paths are reserved.

## Adding a kind of block

Add an entry to `cms.BlockTypes` with its text fields (plain or Markdown, required or not, maximum length)
and image fields. Its renderer and form come with the editor and public pages.
