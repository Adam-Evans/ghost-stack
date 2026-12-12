# CMS

An optional content system for public pages, built into the app: no hosted service, no SDK, and no HTML from
editors. The [spec on #43](https://github.com/Adam-Evans/ghost-stack/issues/43) holds the decisions behind it.

**Status:** the core, the Markdown subset, image storage and the editor are in. Public pages at `/{lang}/{slug}`
come with the storefront layout (#36, then #49).

## Turning it on

Set `EDITOR_EMAILS` to the people who may edit, comma-separated: `EDITOR_EMAILS=ada@example.com,bob@example.com`.
They sign in as usual and find **Edit the site's pages** on their account page (`/admin/cms`). Everyone else,
signed in or not, gets a 404 there: the editor isn't advertised. Removing an address takes effect on that
person's next request; what they wrote stays in the history.

## The editor

Everything is an ordinary form, so it works without JavaScript; htmx only makes it smoother.

- **Pages** lists each page with its state in every language: live, changes to publish, ready to publish, or
  how many fields are still empty.
- **The default language edits the structure:** add a text or image block, move blocks up and down, remove them,
  and choose each image block's picture from the uploads. **Other languages translate:** each field shows the
  default language's wording above it, and the blocks can't be changed there.
- **Saving** adds a revision. If someone saved the page since you opened it, nothing is saved: you get a 409 with
  your changes still in the form and who saved when, and saving again is a deliberate choice to replace theirs.
- **Publish this version** makes the revision live in every language that's complete. **Preview** shows any
  revision in any language (`noindex`, editors only). **History** lists every revision with **Restore**, which
  copies an old one back as the newest draft.
- **Upload an image** streams the file straight into the media store, with no temporary files, so it works on a
  read-only filesystem.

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

## Markdown

Longer text fields (`Markdown` in `cms.BlockTypes`) take a small subset:

| Write | Get |
|---|---|
| A blank line | A new paragraph |
| `### Heading`, `#### Heading` | A subheading (the block's own heading is the h2) |
| `- item` or `1. item` | A list; indent a line to continue an item |
| `**bold**`, `*italic*` | Bold, italic |
| `[text](https://…)` | A link to `http(s):`, `mailto:`, a path on this site (`/about`) or a fragment (`#faq`) |
| `\*` | A literal `*` (also `\ [ ] ( ) # _ + - . !` and backtick) |

Anything else, HTML included, is shown as text. `cms.ParseMarkdown` returns a tree, not HTML, and
`view.CMSMarkdown` renders it with templ's escaping, so no markup an editor types reaches the page. A link
to anything else, `javascript:` and `data:` included, keeps its text and loses the link.
`FuzzCMSMarkdown` checks that the output only ever holds these elements, with an `href` that `cms.SafeHref`
allows.

## Images

`Service.Upload` takes a JPEG, PNG or WebP of at most 15 MB and 50 megapixels:

- **Checked before decoding:** the size from the file's header is checked first, so a small file claiming
  enormous dimensions is refused before it uses any memory. One upload is decoded at a time.
- **Re-encoded:** a phone photo's rotation is applied, then the image is saved as a new JPEG (quality 82), or
  as PNG when it has transparency. EXIF and GPS data, and anything appended to the file, are left behind.
- **Resized:** copies at 640, 1280 and 1920 px wide are made where the original is wider
  (`golang.org/x/image`, from the Go team).
- **Named by content:** files are `<sha256>.jpg` and `<sha256>-<width>.jpg` in `MEDIA_DIR`. Each is written to a
  temporary name and renamed into place; the database row comes last. Uploading the same picture twice stores
  it once.
- **Served** at `/media/<file>` with a one-year `immutable` cache and no gzip. Only names of that exact shape
  are opened, through an `os.Root`, so nothing outside the folder is reachable.
- **Pages can only use uploaded images:** saving a page that names an unknown image is refused.

Backups: see [deploy.md](deploy.md#uploaded-images).
