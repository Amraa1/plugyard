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

The workflow publishes only when the latest stable release has every file that the download page offers. Publish the release first. If the workflow ran earlier, run it again.

When updating for a Plugyard release, check the install links, image tag, command examples, and protocol claims against that release. Keep the public page URLs stable and label any unreleased behavior as a preview.

For the first deployment, set the repository's **Settings → Pages → Source** to **GitHub Actions**. The Documentation workflow builds pull requests and publishes from `main`. Use **Run workflow** on `main` if Pages is enabled after the initial merge.

Once the homepage is live, set the repository's **About → Website** to `https://amraa1.github.io/plugyard/`. The next stable release copies `docker/README.md` and its guide links to Docker Hub.

After deploying, add the [URL-prefix property](https://support.google.com/webmasters/answer/34592) `https://amraa1.github.io/plugyard/` in Google Search Console. Verify ownership using the HTML file method and place Google's verification file in `public/`. Deploy it and submit `https://amraa1.github.io/plugyard/sitemap-index.xml`. Inspect the homepage URL, request indexing, and use the Performance report to track queries such as `EV charger simulator` and `OCPP charger simulator`.
