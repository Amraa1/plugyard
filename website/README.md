# Plugyard documentation

The public guides live in `src/content/docs/`. Build them with Node.js 24 from this directory.

```sh
npm ci
npm run check
npm run build
npm run check-site
npm run preview
```

`npm run check-site` reads the built pages without JavaScript. It fails on broken links and fragments, pages missing from the sitemap, images without an `alt` attribute, malformed structured data, titles or descriptions that repeat, published addresses that are gone, and a missing Google verification file. Heavy pages give a warning. The Documentation workflow runs it on every pull request. `npm test` checks that it finds each of these.

Open `/plugyard/` on the preview server. Use `npm run dev` for live editing and the preview build to test the sitemap and site search.

## Analytics

The published website can count visits with Google Analytics 4, after the visitor agrees. Set the repository variable `GA_MEASUREMENT_ID` to the `G-…` ID of a web data stream to turn it on, and remove it to turn it off. Pull requests, previews, local builds and release branches have no analytics code, and the site check fails if they do.

In the data stream, turn **Enhanced measurement** off. Otherwise Google records more than the [privacy page](src/content/docs/privacy.mdx) says. Register `file` as an event-scoped custom dimension to see which file was downloaded.

| Event | When |
| --- | --- |
| `page_view` | A page opens. The address is sent without its query and fragment |
| `guide_read` | The end of a guide is reached after at least 30 seconds |
| `download` | A release file is clicked, with `file` as its name |
| `github_click` | Another link to the repository is clicked |
| `command_copy` | The copy button of a code block is used. The text is not sent |

These events show interest, not installations. Update the privacy page before you add another.

## Search Console

The verification file in `public/` proves ownership. Nobody has recorded a baseline yet, because this needs the account of the owner. Before the v1.3.0 website goes live, note here the sitemap status and the clicks, impressions and top queries of the last 28 days, and compare them 28 days after Google has read the new pages.

## Publish

The workflow publishes only when the latest stable release has every file that the download page offers. Publish the release first. If the workflow ran earlier, run it again.

When updating for a Plugyard release, check the install links, image tag, command examples, and protocol claims against that release. Keep the public page URLs stable and label any unreleased behavior as a preview.

For the first deployment, set the repository's **Settings → Pages → Source** to **GitHub Actions**. The Documentation workflow builds pull requests and publishes from `main`. Use **Run workflow** on `main` if Pages is enabled after the initial merge.

Once the homepage is live, set the repository's **About → Website** to `https://amraa1.github.io/plugyard/`. The next stable release copies `docker/README.md` and its guide links to Docker Hub.

After deploying, add the [URL-prefix property](https://support.google.com/webmasters/answer/34592) `https://amraa1.github.io/plugyard/` in Google Search Console. Verify ownership using the HTML file method and place Google's verification file in `public/`. Deploy it and submit `https://amraa1.github.io/plugyard/sitemap-index.xml`. Inspect the homepage URL, request indexing, and use the Performance report to track queries such as `EV charger simulator` and `OCPP charger simulator`.
