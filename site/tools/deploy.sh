#!/usr/bin/env bash
# Deploy site/ to getr3.dev: site/tools/deploy.sh SSH_HOST
# Stamps the CSS and JS links with their content hash, because Cloudflare lets
# browsers keep those files for hours after a deploy. The page goes last, so it
# never points at files that are not there yet.
set -euo pipefail
host=${1:?usage: deploy.sh SSH_HOST}
cd "$(dirname "$0")/.."
v=$(cat style.css app.js | shasum -a 256 | cut -c1-10)
page=$(sed -E "s/\"(style\.css|app\.js)\"/\"\1?v=$v\"/" index.html)
[ "$(grep -c "?v=$v\"" <<<"$page")" = 2 ]
COPYFILE_DISABLE=1 tar -czf - style.css app.js logo.svg robots.txt sitemap.xml img |
  ssh "$host" 'umask 022 && tar -C /srv/getr3.dev --no-same-owner --no-same-permissions -xzf -'
ssh "$host" 'umask 022 && cat > /srv/getr3.dev/index.html.new && mv /srv/getr3.dev/index.html.new /srv/getr3.dev/index.html' <<<"$page"
