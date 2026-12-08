# Publish release-based documentation at stable URLs

Plugyard publishes a single public documentation site at `https://amraa1.github.io/plugyard/`, with Astro and Starlight turning Markdown in `website/` into HTML served by GitHub Pages. GitHub Actions deploys docs from `main` independently of CLI releases, while examples and feature claims describe the latest public release so readers can reproduce them with the installed CLI or image. Keep the homepage and guide URLs stable as releases change so existing links and search results keep leading to current documentation.
