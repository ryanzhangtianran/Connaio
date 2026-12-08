#!/bin/sh
# attach.sh uploads files to the release of the pushed tag ($GITHUB_REF_NAME), making the release
# first if no workflow has yet.
set -eu
tag=$GITHUB_REF_NAME repo=$GITHUB_REPOSITORY
if ! gh release view "$tag" -R "$repo" >/dev/null 2>&1; then
	notes_file="${RUNNER_TEMP:-/tmp}/notes.md"
	prev=$(gh release list -R "$repo" --exclude-drafts --exclude-pre-releases --limit 1 --json tagName -q '.[0].tagName' 2>/dev/null || true)
	if [ -n "$prev" ]; then
		old=${prev#v}
		new=${tag#v}
		gh release view "$prev" -R "$repo" --json body -q .body | awk -v o="$old" -v n="$new" '{
			while ((i = index($0, o)) > 0) {
				printf "%s%s", substr($0, 1, i - 1), n
				$0 = substr($0, i + length(o))
			}
			print
		}' > "$notes_file"
	else
		printf 'Release %s\n' "$tag" > "$notes_file"
	fi
	pre=
	case $tag in *-*) pre=--prerelease ;; esac # a test build (v1.0.0-rc.1): not offered as the latest
	# two workflows can get here at once: the second's create fails, the release being there
	gh release create "$tag" -R "$repo" --verify-tag $pre --title "Connaio $tag" --notes-file "$notes_file" ||
		gh release view "$tag" -R "$repo" >/dev/null
fi
gh release upload "$tag" "$@" --clobber -R "$repo"
