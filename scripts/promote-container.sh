#!/usr/bin/env bash
# Promote only an already-smoked immutable image. Callers must pass the exact
# digest returned by the build; this script never builds or mutates that digest.
set -euo pipefail

: "${IMAGE:?IMAGE is required}"
: "${DIGEST:?DIGEST is required}"
: "${IMAGE_TAG:?IMAGE_TAG is required}"
: "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"
PUBLISH_LATEST=${PUBLISH_LATEST:-false}
[[ "$DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo 'invalid image digest' >&2; exit 1; }
source="$IMAGE@$DIGEST"
is_version=false
is_stable=false
candidate="$IMAGE_TAG"
[[ "$candidate" != v* ]] || candidate=${candidate#v}
if node --input-type=module - "$candidate" <<'NODE'
import { parseReleaseVersion } from "./scripts/release-preflight.mjs";
try {
  const version = parseReleaseVersion(`v${process.argv[2]}`);
  if (version.isPrerelease) process.exitCode = 2;
} catch {
  // Custom tags such as edge are valid image tags, but never enter latest order.
  process.exitCode = 1;
}
NODE
then
  is_version=true
  is_stable=true
else
  status=$?
  if [ "$status" -eq 2 ]; then
    is_version=true
  fi
fi

docker buildx imagetools create --tag "$IMAGE:$IMAGE_TAG" "$source"
promoted=("$IMAGE_TAG")
if [[ "$IMAGE_TAG" == v* ]] && [ "$is_version" = true ]; then
  docker buildx imagetools create --tag "$IMAGE:${IMAGE_TAG#v}" "$source"
  promoted+=("${IMAGE_TAG#v}")
fi
if [ "$PUBLISH_LATEST" = true ] && [ "$is_stable" = true ]; then
  : "${GH_TOKEN:?GH_TOKEN is required for latest-version comparison}"
  owner=${GITHUB_REPOSITORY%/*}
  package=${GITHUB_REPOSITORY#*/}
  package=${package,,}
  published=()
  for _ in $(seq 1 10); do
    if ! pages=$(gh api --paginate --slurp \
      "orgs/$owner/packages/container/$package/versions?per_page=100" 2>/dev/null); then
      pages=$(gh api --paginate --slurp \
        "users/$owner/packages/container/$package/versions?per_page=100")
    fi
    mapfile -t published < <(jq -r '.[][] | .metadata.container.tags[]?' <<<"$pages" | sort -u)
    printf '%s\n' "${published[@]}" | grep -Fx "$IMAGE_TAG" > /dev/null && break
    sleep 2
  done
  printf '%s\n' "${published[@]}" | grep -Fx "$IMAGE_TAG" > /dev/null || {
    echo "promoted tag is not visible in the package inventory; refusing latest" >&2
    exit 1
  }
  set +e
  newer=$(node --input-type=module - "$candidate" "${published[@]}" <<'NODE'
import { compareVersions, parseReleaseVersion } from "./scripts/release-preflight.mjs";
const candidate = parseReleaseVersion(`v${process.argv[2]}`);
for (const tag of process.argv.slice(3)) {
  if (!/^v?\d+\.\d+\.\d+$/.test(tag)) continue;
  const version = parseReleaseVersion(tag.startsWith("v") ? tag : `v${tag}`);
  if (compareVersions(version, candidate) > 0) {
    console.log(`NEWER ${tag}`);
    process.exitCode = 1;
    break;
  }
}
NODE
  )
  status=$?
  set -e
  if [ "$status" -ne 0 ]; then
    if [[ "$newer" == NEWER\ * ]]; then
      echo "not promoting latest: $newer is newer than $candidate"
    else
      echo 'failed to compare published stable container versions' >&2
      exit "$status"
    fi
  else
    docker buildx imagetools create --tag "$IMAGE:latest" "$source"
    promoted+=(latest)
  fi
fi
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  {
    echo '### Promoted verified image'
    echo "- Digest: \`$DIGEST\`"
    for tag in "${promoted[@]}"; do
      printf -- '- Tag: `%s:%s`\n' "$IMAGE" "$tag"
    done
  } >> "$GITHUB_STEP_SUMMARY"
fi
