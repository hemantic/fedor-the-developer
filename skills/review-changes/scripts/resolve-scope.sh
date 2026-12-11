#!/usr/bin/env bash
# Resolve review scope: named target, else uncommitted, else diff vs main, else empty.
# Prints machine-readable lines for the review skill parent agent.
#
# Usage:
#   resolve-scope.sh
#   resolve-scope.sh tag-to-head
#   resolve-scope.sh range <A>...<B>   # or A..B, or A (implies A...HEAD)
#   resolve-scope.sh files <path>...
#   resolve-scope.sh branch <ref>
#   resolve-scope.sh self-review       # autonomous mode, see SKILL.md section 5
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# Paths we never treat as reviewable noise when only they are dirty.
is_noise() {
  case "$1" in
    .env|.env.*|*.pem|storage/oauth-*.key|auth.json)
      return 0
      ;;
  esac
  return 1
}

emit_empty() {
  local reason="${1:-}"
  echo "SCOPE=empty"
  echo "DIFF_CMD="
  echo "FILES_BEGIN"
  echo "FILES_END"
  if [[ -n "$reason" ]]; then
    echo "REASON=$reason"
  fi
  exit 0
}

emit_range_scope() {
  local scope_name="$1"
  local range_spec="$2"
  local files

  if ! files="$(git diff --name-only "$range_spec" 2>/dev/null)"; then
    emit_empty "invalid or unresolved range: $range_spec"
  fi

  if [[ -z "$(echo "$files" | sed '/^$/d')" ]]; then
    emit_empty "no commits in range $range_spec"
  fi

  echo "SCOPE=$scope_name"
  echo "RANGE=$range_spec"
  echo "DIFF_CMD=git diff ${range_spec}"
  echo "FILES_BEGIN"
  echo "$files"
  echo "FILES_END"
  exit 0
}

normalize_range_spec() {
  local spec="$1"
  # Triple-dot preferred for review (merge-base semantics).
  if [[ "$spec" == *...* ]]; then
    echo "$spec"
  elif [[ "$spec" == *..* ]]; then
    # Keep two-dot as given (exact path between commits).
    echo "$spec"
  else
    echo "${spec}...HEAD"
  fi
}

resolve_named_tag_to_head() {
  local tag
  if ! tag="$(git describe --tags --abbrev=0 2>/dev/null)"; then
    emit_empty "no tags found for tag-to-head"
  fi
  emit_range_scope "tag-to-head" "${tag}...HEAD"
}

resolve_named_range() {
  local raw="${1:-}"
  if [[ -z "$raw" ]]; then
    echo "resolve-scope.sh: range requires a spec (e.g. v1.12.6...HEAD)" >&2
    exit 2
  fi
  local spec
  spec="$(normalize_range_spec "$raw")"
  emit_range_scope "range" "$spec"
}

resolve_named_files() {
  if [[ "$#" -lt 1 ]]; then
    echo "resolve-scope.sh: files requires at least one path" >&2
    exit 2
  fi

  local paths=("$@")
  local existing=()
  local p
  for p in "${paths[@]}"; do
    if [[ -e "$p" ]] || git cat-file -e "HEAD:$p" 2>/dev/null; then
      existing+=("$p")
    elif git ls-files --error-unmatch -- "$p" >/dev/null 2>&1; then
      existing+=("$p")
    else
      # Still include path if it appears in the working tree status (deleted).
      if git status --porcelain -- "$p" 2>/dev/null | grep -q .; then
        existing+=("$p")
      fi
    fi
  done

  if [[ "${#existing[@]}" -eq 0 ]]; then
    emit_empty "none of the named paths exist: ${paths[*]}"
  fi

  local quoted=()
  for p in "${existing[@]}"; do
    quoted+=("$(printf '%q' "$p")")
  done

  echo "SCOPE=files"
  echo "DIFF_CMD=git diff HEAD -- ${quoted[*]} && git diff --cached -- ${quoted[*]} && git status --porcelain -- ${quoted[*]}"
  echo "FILES_BEGIN"
  printf '%s\n' "${existing[@]}"
  echo "FILES_END"
  exit 0
}

resolve_named_branch() {
  local ref="${1:-}"
  if [[ -z "$ref" ]]; then
    echo "resolve-scope.sh: branch requires a ref" >&2
    exit 2
  fi

  if ! git rev-parse --verify --quiet "$ref" >/dev/null; then
    emit_empty "unknown branch/ref: $ref"
  fi

  local merge_base
  if ! merge_base="$(git merge-base HEAD "$ref" 2>/dev/null)"; then
    emit_empty "no common ancestor between HEAD and $ref"
  fi

  # Prefer reviewing the named branch tip when it is not an ancestor of HEAD
  # (e.g. checking out main and reviewing feature/foo).
  local tip="HEAD"
  local range_spec="${merge_base}...HEAD"
  if ! git merge-base --is-ancestor "$ref" HEAD 2>/dev/null; then
    tip="$ref"
    range_spec="${merge_base}...${ref}"
  fi

  local files
  files="$(git diff --name-only "$range_spec" || true)"

  if [[ -z "$(echo "$files" | sed '/^$/d')" ]]; then
    emit_empty "no commits for branch $ref (range $range_spec)"
  fi

  echo "SCOPE=branch"
  echo "BASE_REF=$ref"
  echo "MERGE_BASE=$merge_base"
  echo "TIP=$tip"
  echo "RANGE=$range_spec"
  echo "DIFF_CMD=git diff ${range_spec}"
  echo "FILES_BEGIN"
  echo "$files"
  echo "FILES_END"
  exit 0
}

# Sets base_ref to origin/main, else main. Called directly, not in $(...), so
# emit_empty exits the script.
select_main_ref() {
  if git rev-parse --verify --quiet origin/main >/dev/null; then
    base_ref="origin/main"
  elif git rev-parse --verify --quiet main >/dev/null; then
    base_ref="main"
  else
    emit_empty "no origin/main or main ref"
  fi
}

# Commits since the SHA in the worktree marker, else the whole branch vs main.
# The delta follows first-parent non-merge commits so main merged into the
# branch since the marker stays out of scope.
resolve_self_review() {
  local marker since="" scope range_spec diff_cmd files merge_base
  marker="$(git rev-parse --git-path review-changes-last)"
  if [[ -f "$marker" ]]; then
    since="$(tr -d '[:space:]' < "$marker")"
  fi

  if [[ -n "$since" ]] && git merge-base --is-ancestor "$since" HEAD 2>/dev/null; then
    scope="self-review-delta"
    range_spec="${since}..HEAD"
    files="$(git log --no-merges --first-parent --name-only --format= "$range_spec" | awk 'NF && !seen[$0]++')"
    diff_cmd="git log -p --no-merges --first-parent ${range_spec}"
  else
    select_main_ref
    if ! merge_base="$(git merge-base HEAD "$base_ref" 2>/dev/null)"; then
      emit_empty "no common ancestor between HEAD and $base_ref"
    fi
    scope="self-review-branch"
    range_spec="${merge_base}...HEAD"
    files="$(git diff --name-only "$range_spec" || true)"
    diff_cmd="git diff ${range_spec}"
  fi

  if [[ -z "$(echo "$files" | sed '/^$/d')" ]]; then
    emit_empty "no committed changes to self-review"
  fi
  if ! echo "$files" | sed '/^$/d' | grep -qvE '\.mdc?$'; then
    emit_empty "markdown-only change"
  fi

  echo "SCOPE=$scope"
  echo "RANGE=$range_spec"
  echo "DIFF_CMD=$diff_cmd"
  echo "FILES_BEGIN"
  echo "$files"
  echo "FILES_END"
  exit 0
}

# --- Named target (precedence 1) ---------------------------------------------
if [[ "$#" -gt 0 ]]; then
  mode="$1"
  shift
  case "$mode" in
    self-review)
      resolve_self_review
      ;;
    tag-to-head)
      resolve_named_tag_to_head
      ;;
    range)
      resolve_named_range "${1:-}"
      ;;
    files)
      resolve_named_files "$@"
      ;;
    branch)
      resolve_named_branch "${1:-}"
      ;;
    *)
      # Bare range / ref shorthand: v1.12.6...HEAD or v1.12.6
      if [[ "$mode" == *".."* ]] || git rev-parse --verify --quiet "$mode" >/dev/null; then
        resolve_named_range "$mode"
      else
        echo "resolve-scope.sh: unknown target '$mode' (use tag-to-head|range|files|branch)" >&2
        exit 2
      fi
      ;;
  esac
fi

# --- Uncommitted (precedence 2) ----------------------------------------------
porcelain="$(git status --porcelain)"
meaningful_uncommitted=0
uncommitted_paths=()

if [[ -n "$porcelain" ]]; then
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" ]] && continue
    # status is 2 chars + space; path may be "old -> new" for renames
    path="${line:3}"
    if [[ "$path" == *" -> "* ]]; then
      path="${path##* -> }"
    fi
    # Untracked: "?? path"
    if [[ "${line:0:2}" == "??" ]]; then
      path="${line:3}"
    fi
    if is_noise "$path"; then
      continue
    fi
    meaningful_uncommitted=1
    uncommitted_paths+=("$path")
  done <<< "$porcelain"
fi

if [[ "$meaningful_uncommitted" -eq 1 ]]; then
  echo "SCOPE=uncommitted"
  echo "DIFF_CMD=git diff HEAD && git diff --cached && git status --porcelain"
  echo "FILES_BEGIN"
  # Unique paths
  printf '%s\n' "${uncommitted_paths[@]}" | awk 'NF && !seen[$0]++'
  echo "FILES_END"
  exit 0
fi

# --- vs main (precedence 3) --------------------------------------------------
select_main_ref
merge_base="$(git merge-base HEAD "$base_ref")"
vs_main_files="$(git diff --name-only "$merge_base"...HEAD || true)"

if [[ -z "$(echo "$vs_main_files" | sed '/^$/d')" ]]; then
  emit_empty "no uncommitted changes and no commits vs $base_ref"
fi

echo "SCOPE=vs-main"
echo "BASE_REF=$base_ref"
echo "MERGE_BASE=$merge_base"
echo "DIFF_CMD=git diff ${merge_base}...HEAD"
echo "FILES_BEGIN"
echo "$vs_main_files"
echo "FILES_END"
exit 0
