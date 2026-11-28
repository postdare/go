#!/usr/bin/env bash
#
# prove-arch-guardrails.sh — prove that the architecture guardrails actually fail.
#
# A check that has never gone red is not a check. It is a comment with a
# t.Fatalf in it, and the difference between the two is discovered the next
# time somebody breaks a rule on purpose and watches nothing happen.
#
# So this script breaks every rule on purpose, one at a time, and records
# what the guardrail said. For each case it:
#
#   1. applies a deliberate violation,
#   2. runs the guardrail that should catch it and records the output,
#   3. restores the tree,
#   4. runs the guardrail again and records that it passed.
#
# A case that does not go red, or that does not come back green after the
# restore, fails this script. So the script itself is the evidence: it can
# be re-run by anybody, at any time, and it checks the guardrails against
# the same standard the guardrails check the code.
#
# The restore copies the touched files back from a snapshot taken before the
# first violation, so the working tree is exactly as it was when the script
# started. The script can therefore be run on a dirty tree -- which is what
# makes it usable as one step of `make check`, before the change has been
# committed.
#
# Usage:
#   scripts/prove-arch-guardrails.sh [--keep-output DIR]
#
# With no --keep-output the recorded output goes to a temporary directory
# that is removed on exit. With it, the output is written to DIR and kept.
#
# The script must be run from the repository root, or from anywhere: it
# works out the repository root from its own path.

set -u

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

KEEP_OUTPUT=""
while [ $# -gt 0 ]; do
  case "$1" in
    --keep-output)
      KEEP_OUTPUT="$2"
      shift 2
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [ -n "$KEEP_OUTPUT" ]; then
  OUT="$KEEP_OUTPUT"
  mkdir -p "$OUT"
  CLEANUP_OUTPUT=0
else
  OUT="$(mktemp -d)"
  CLEANUP_OUTPUT=1
fi

cleanup() {
  if [ "$CLEANUP_OUTPUT" = "1" ] && [ -d "$OUT" ]; then
    rm -rf "$OUT"
  fi
  if [ -n "${SNAPSHOT_DIR:-}" ] && [ -d "$SNAPSHOT_DIR" ]; then
    rm -rf "$SNAPSHOT_DIR"
  fi
}
trap cleanup EXIT

# The files a violation may touch. They are restored after every case, so a
# case that leaves the tree dirty is a case that fails loudly rather than
# quietly corrupting the next one.
TOUCHED=(
  "internal/handler/router.go"
  "internal/handler/attachments.go"
  "internal/handler/attachments_test.go"
  "internal/handler/dashboard.go"
  "internal/handler/logs.go"
  "internal/app/user/user.go"
  "internal/app/user/service.go"
  "internal/app/task/stage.go"
  "main.go"
  "internal/archtest/layering_test.go"
  "internal/archtest/errorcode_test.go"
  "internal/app/report/service.go"
  "internal/wire/wire.go"
  "internal/cli/serve.go"
  "internal/mcp/local.go"
  "internal/apierr/apierr.go"
)

# The directories a violation may touch. A case may rewrite a whole
# directory -- the case that renames the HTTP layer rewrites every file
# that mentions it -- and a restore that only put back the files named
# above would leave the rest of the directory rewritten.
#
# So the directories are snapshotted as well, and a directory is restored
# as a whole: the copy is put back over the tree, and the files the case
# ADDED are removed.
TOUCHED_DIRS=(
  "internal/handler"
  "internal/app/user"
  "internal/archtest"
  "internal/cli"
  "internal/mcp"
  "internal/apierr"
  "internal/wire"
  "internal/app/report"
  "internal/app/task"
)

# The restore is a copy back from a snapshot, not a `git checkout`.
#
# A checkout restores the file to the last commit, which throws away any
# uncommitted work in it -- including the work of the change the guardrails
# are being run for. That made this script refuse to run on a dirty tree,
# which meant it could only be run after committing, which meant it could
# not be part of a check that runs before the commit.
#
# So the files are copied aside before the first violation and copied back
# after every one. The working tree is exactly as it was before the script
# ran, whether it was clean or not, and the script can be run at any point
# in a change's life.
SNAPSHOT_DIR="$(mktemp -d)"
snapshot() {
  local file
  for file in "${TOUCHED[@]}"; do
    if [ -f "$file" ]; then
      mkdir -p "$SNAPSHOT_DIR/$(dirname "$file")"
      cp "$file" "$SNAPSHOT_DIR/$file"
    fi
  done
  local dir
  for dir in "${TOUCHED_DIRS[@]}"; do
    if [ -d "$dir" ]; then
      mkdir -p "$SNAPSHOT_DIR/$(dirname "$dir")"
      # The contents are copied, not the directory itself. "cp -r src dst"
      # copies INTO dst when dst already exists -- and dst does exist
      # here, because the file loop above may have created it -- so the
      # copy would nest the directory inside itself.
      mkdir -p "$SNAPSHOT_DIR/$dir"
      cp -r "$dir/." "$SNAPSHOT_DIR/$dir/"
    fi
  done
}

restore() {
  local file

  # A case may have MOVED a directory: the case that renames the rule's
  # subject moves internal/handler to internal/transport and leaves a stub
  # behind. The snapshot restores the FILES, but the directories have to be
  # put back first, or the copy writes into a tree that is not the one it
  # started from.
  #
  # The rename case leaves BOTH: the moved copy under its new name, and a
  # stub under the old one. Both have to go before the files are restored,
  # or the stub makes the rule's subject look like it still exists.
  if [ -d internal/transport ]; then
    rm -rf internal/transport
  fi

  # Only the paths a case is known to ADD are removed. A blanket "git clean"
  # would delete the checks themselves when they are new and untracked, and
  # the next case would fail to build for no reason of its own.
  rm -rf internal/shared internal/handler/transport internal/legacyuser internal/legacy 2>/dev/null || true
  rm -f internal/handler/README.md 2>/dev/null || true

  for file in "${TOUCHED[@]}"; do
    if [ -f "$SNAPSHOT_DIR/$file" ]; then
      mkdir -p "$(dirname "$file")"
      cp "$SNAPSHOT_DIR/$file" "$file"
    fi
  done

  # The directories are restored as a whole. A case that rewrites every
  # file of a directory -- the rename case does -- would otherwise leave
  # the files it did not name rewritten, and the next case would be run
  # against a tree that is not the one the script started from.
  #
  # The directory is removed and copied back, so the files the case added
  # go with it. The checks are snapshotted too, so they survive.
  local dir
  for dir in "${TOUCHED_DIRS[@]}"; do
    if [ -d "$SNAPSHOT_DIR/$dir" ]; then
      rm -rf "$dir"
      mkdir -p "$dir"
      # The contents are copied, not the directory itself: "cp -r src dst"
      # would create dst/src when dst exists, and the tree would end up
      # holding a copy of itself.
      cp -r "$SNAPSHOT_DIR/$dir/." "$dir/"
    fi
  done
}

CASES_RUN=0
CASES_FAILED=0

banner() {
  echo ""
  echo "================================================================"
  echo "$1"
  echo "================================================================"
}

# run_case <name> <guardrail test> <python file that applies the violation>
#
# Applies the violation, records the red output, restores, records the
# green output, and fails if the red output is not a failure or the green
# output is not a pass.
#
# The violator has to say that it applied the violation. A violator that
# quietly changed nothing -- because the code it was written against has
# moved -- would otherwise look exactly like a guardrail that did not go
# red, and the two are told apart only by reading the diff. So the violator
# prints a line saying what it changed, and this checks it is there.
run_case() {
  local name="$1"
  local test="$2"
  local violator="$3"

  CASES_RUN=$((CASES_RUN + 1))

  banner "CASE $name"
  echo "--- applying the deliberate violation ---"
  local applied
  applied="$(python3 "$violator")" || {
    echo "could not apply the violation" >&2
    CASES_FAILED=$((CASES_FAILED + 1))
    restore
    return
  }
  echo "$applied"

  if ! echo "$applied" | grep -q "APPLIED"; then
    echo "CASE $name FAILED: the violation did not apply."
    echo "  The violator is written against code that has moved. A violator that"
    echo "  changes nothing looks exactly like a guardrail that does not go red,"
    echo "  and the two must not be confused."
    CASES_FAILED=$((CASES_FAILED + 1))
    restore
    return
  fi

  go test ./internal/archtest/ -run "$test" -count=1 > "$OUT/$name.red.txt" 2>&1
  local red_status=$?
  echo "--- red: the guardrail under test ---"
  cat "$OUT/$name.red.txt"

  restore

  go test ./internal/archtest/ -run "$test" -count=1 > "$OUT/$name.green.txt" 2>&1
  local green_status=$?
  echo ""
  echo "--- green: after restoring ---"
  cat "$OUT/$name.green.txt"

  if [ "$red_status" -eq 0 ]; then
    echo "CASE $name FAILED: the guardrail did not go red on a deliberate violation."
    CASES_FAILED=$((CASES_FAILED + 1))
    return
  fi
  if [ "$green_status" -ne 0 ]; then
    echo "CASE $name FAILED: the guardrail did not come back green after the restore."
    CASES_FAILED=$((CASES_FAILED + 1))
    return
  fi
  echo ""
  echo "CASE $name OK: red on the violation, green after the restore."
}

# ---------------------------------------------------------------------------
# The violations.
#
# Each one is written as a Python script because a violation that cannot be
# applied is a case that proves nothing, and a script that says exactly what
# it changes is easier to read than a sed expression.
# ---------------------------------------------------------------------------

VIO_DIR="$(mktemp -d)"

cat > "$VIO_DIR/1a_handler_holds_a_database_handle.py" <<'PYEOF'
# The Handler holds a database handle again.
path = "internal/handler/router.go"
original = open(path).read()
source = original
source = source.replace(
    "type Handler struct {\n\tConfig *config.Config",
    "type Handler struct {\n\tDB     *gorm.DB\n\tConfig *config.Config",
)
source = source.replace(
    '\t"github.com/hellodeveye/postdare-go/internal/config"',
    '\t"github.com/hellodeveye/postdare-go/internal/config"\n\t"gorm.io/gorm"',
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/1b_handler_runs_a_query_through_a_helper.py" <<'PYEOF'
# A handler borrows a database handle for one call and queries with it.
path = "internal/handler/attachments.go"
original = open(path).read()
source = original
source = source.replace(
    "func (h *Handler) GetAttachment(c *gin.Context) {",
    "func (h *Handler) GetAttachment(c *gin.Context) {\n"
    "\tvar found model.Attachment\n"
    "\t_ = h.database().Where(\"id = ?\", 1).First(&found).Error",
)
source = source.replace(
    '\t"github.com/hellodeveye/postdare-go/internal/apierr"',
    '\t"github.com/hellodeveye/postdare-go/internal/apierr"\n'
    '\t"github.com/hellodeveye/postdare-go/internal/model"',
)
source = source.replace(
    '\t"github.com/hellodeveye/postdare-go/internal/util"',
    '\t"github.com/hellodeveye/postdare-go/internal/util"\n\t"gorm.io/gorm"',
)
source += "\n\nfunc (h *Handler) database() *gorm.DB {\n\treturn nil\n}\n"
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/1c_handler_queries_through_the_service_handle.py" <<'PYEOF'
# A handler queries the database through the handle the service layer holds.
path = "internal/handler/dashboard.go"
original = open(path).read()
source = original
source = source.replace(
    "func (h *Handler) DashboardSummary(c *gin.Context) {",
    "func (h *Handler) DashboardSummary(c *gin.Context) {\n"
    "\tvar total int64\n"
    "\t_ = h.Service.DB.Model(&model.Project{}).Count(&total).Error",
)
if "internal/model" not in source:
    source = source.replace(
        '\t"github.com/hellodeveye/postdare-go/internal/util"',
        '\t"github.com/hellodeveye/postdare-go/internal/model"\n'
        '\t"github.com/hellodeveye/postdare-go/internal/util"',
    )
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/2a_app_layer_imports_the_http_layer.py" <<'PYEOF'
# An application layer imports the HTTP layer.
path = "internal/app/user/user.go"
original = open(path).read()
source = original
source = source.replace(
    "import (",
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/handler"',
    1,
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/2b_app_layer_imports_the_composition_root.py" <<'PYEOF'
# An application layer imports the composition root, which would close a
# cycle.
path = "internal/app/user/user.go"
original = open(path).read()
source = original
source = source.replace(
    "import (",
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/wire"',
    1,
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/3_app_layers_import_each_other.py" <<'PYEOF'
# One application layer imports another.
path = "internal/app/user/service.go"
original = open(path).read()
source = original
source = source.replace(
    "import (",
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/app/board"',
    1,
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/3b_the_app_layer_exception_goes_stale.py" <<'PYEOF'
# A recorded exception names an import that is no longer there.
#
# The list of exceptions is empty at the moment, so the violation records one
# that points at an import which does not exist: the task layer does not
# import the report layer any more. The check that reads the list has to go
# red on it, because an exception that points at an import which is gone
# describes nothing.
path = "internal/archtest/layering_test.go"
original = open(path).read()
source = original
source = source.replace(
    "var appLayerPairExceptions = []appLayerPair{}",
    "var appLayerPairExceptions = []appLayerPair{\n"
    "\t{\n"
    '\t\tFrom: "app/task",\n'
    '\t\tTo:   "app/report",\n'
    '\t\tFile: "internal/app/task/stage.go",\n'
    '\t\tReason: "an exception for an import that is not there",\n'
    '\t\tRemoveWhen: "never",\n'
    "\t},\n"
    "}",
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/4_handler_holds_the_composition_root.py" <<'PYEOF'
# The Handler holds the composition root, which is a way to reach every
# domain without going through the layer that owns the rules.
path = "internal/handler/router.go"
original = open(path).read()
source = original
source = source.replace(
    "type Handler struct {\n\tConfig *config.Config",
    "type Handler struct {\n\tConfig *config.Config\n\tServer *wire.Server",
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/4b_the_service_call_exception_goes_stale.py" <<'PYEOF'
# The recorded exception names a field the Handler no longer holds.
path = "internal/archtest/layering_test.go"
original = open(path).read()
source = original
source = source.replace(
    "var serviceCallExceptions = map[string]string{}",
    "var serviceCallExceptions = map[string]string{\n\t\"Gone\": \"a field that is not there\",\n}",
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/5_an_error_code_written_outside_internal.py" <<'PYEOF'
# An error code written as a string literal, outside the directory the
# existing guardrail scans.
path = "main.go"
original = open(path).read()
source = original
source = source.replace(
    'import (\n\t"fmt"\n\t"io"\n\t"os"\n',
    'import (\n\t"fmt"\n\t"io"\n\t"os"\n\n'
    '\t"github.com/gin-gonic/gin"\n'
    '\t"github.com/hellodeveye/postdare-go/internal/util"\n',
)
source = source.replace(
    "func usage(w io.Writer) {",
    "func leakHandler(c *gin.Context) {\n"
    '\tutil.Error(c, 400, "INVALID_PAYLOAD", "leaked", nil)\n'
    "}\n\nfunc usage(w io.Writer) {",
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/6_an_error_code_passed_through_a_variable.py" <<'PYEOF'
# An error code that is the right value but is not a reference to the table.
path = "internal/handler/dashboard.go"
original = open(path).read()
source = original
source = source.replace(
    "func (h *Handler) DashboardSummary(c *gin.Context) {",
    "func (h *Handler) DashboardSummary(c *gin.Context) {\n"
    "\tcode := apierr.NOT_FOUND\n"
    '\tutil.Error(c, 404, code, "leaked through a variable", nil)',
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/7_a_rule_whose_subject_is_gone.py" <<'PYEOF'
# A rule that names a package which no longer exists.
#
# This is the shape that used to pass silently: the check reads the import
# paths, finds none that match a package that is not there any more, and
# reports success without having looked at anything.
path = "internal/archtest/layering_test.go"
original = open(path).read()
source = original
source = source.replace(
    '"wire":    "the composition root',
    '"service": "the composition root',
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/8a_a_helper_struct_vouches_for_the_handlers_field.py" <<'PYEOF'
# The Handler holds the composition root, and an unrelated struct in the
# same package has a field with the SAME NAME holding an application layer.
#
# The guardrail keyed the application-layer fields by their NAME, taken from
# every struct in the package, so the helper's field name vouched for the
# Handler's field.
path = "internal/handler/router.go"
original = open(path).read()
source = original
source = source.replace(
    "type Handler struct {\n\tConfig *config.Config",
    "type Handler struct {\n\tRoot   *wire.Server\n\tConfig *config.Config",
)
source = source.replace(
    "func New(srv *wire.Server, appVersion string) *Handler {",
    "// helper is an unrelated struct whose field NAME collides with the\n"
    "// Handler's.\n"
    "type helper struct {\n\tRoot *board.BoardService\n}\n\n"
    "func New(srv *wire.Server, appVersion string) *Handler {",
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
    open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/8b_the_handler_queries_with_a_method_the_list_does_not_name.py" <<'PYEOF'
# The handler reaches the database through an application layer's exported
# database handle, using a query-builder method the guardrail's list of
# names does not contain.
#
# The guardrail decided what a call was by the METHOD NAME first, so a name
# the list did not hold meant the receiver was never looked at.
path = "internal/handler/dashboard.go"
original = open(path).read()
source = original
source = source.replace(
    "func (h *Handler) DashboardSummary(c *gin.Context) {",
    "func (h *Handler) DashboardSummary(c *gin.Context) {\n"
    "\tvar p model.Project\n"
    "\t_ = h.Board.DB.FirstOrCreate(&p, \"name = ?\", \"x\").Error",
)
if '"internal/model"' not in source:
    source = source.replace(
        '\t"github.com/hellodeveye/postdare-go/internal/util"',
        '\t"github.com/hellodeveye/postdare-go/internal/model"\n'
        '\t"github.com/hellodeveye/postdare-go/internal/util"',
    )
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
    open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/8c_an_app_layer_imports_a_subpackage_of_the_transport.py" <<'PYEOF'
# An application layer imports a SUBPACKAGE of the HTTP layer.
#
# The guardrail compared the imported package with its list by equality, so
# internal/handler/transport was not internal/handler and the rule did not
# apply to it.
import os

os.makedirs("internal/handler/transport", exist_ok=True)
open("internal/handler/transport/transport.go", "w").write(
    "package transport\n\n"
    "// Version is a piece of the HTTP layer, in a subpackage.\n"
    "const Version = \"1\"\n"
)

path = "internal/app/user/service.go"
original = open(path).read()
source = original
source = source.replace(
    "import (",
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/handler/transport"',
    1,
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
    open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/8d_an_app_layer_reaches_another_through_a_middleman.py" <<'PYEOF'
# One application layer depends on another through a package outside
# internal/app.
#
# The guardrail read the DIRECT imports only, so the dependency -- and the
# cycle it can create -- was invisible.
import os

os.makedirs("internal/shared", exist_ok=True)
open("internal/shared/shared.go", "w").write(
    "package shared\n\n"
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/app/board"\n)\n'
)

path = "internal/app/user/service.go"
original = open(path).read()
source = original
source = source.replace(
    "import (",
    'import (\n\t_ "github.com/hellodeveye/postdare-go/internal/shared"',
    1,
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
    open(path, "w").write(source)
PYEOF

cat > "$VIO_DIR/8e_the_rule_survives_the_subject_being_renamed.py" <<'PYEOF'
# The HTTP layer is renamed, and the old directory is left behind holding
# nothing but a README.
#
# The guardrail's "does the rule's subject still exist" check looked for a
# DIRECTORY. A directory with no Go file in it holds no package, so the
# rule had stopped applying -- and it went on passing.
import os

os.rename("internal/handler", "internal/transport")
for root, dirs, files in os.walk("."):
    if ".git" in root or root.startswith("./web"):
        continue
    for name in files:
        if not name.endswith(".go"):
            continue
        path = os.path.join(root, name)
        source = open(path).read()
        source = source.replace(
            "github.com/hellodeveye/postdare-go/internal/handler",
            "github.com/hellodeveye/postdare-go/internal/transport",
        )
        source = source.replace("package handler", "package transport")
        source = source.replace("handler.", "transport.")
        open(path, "w").write(source)

os.makedirs("internal/handler", exist_ok=True)
open("internal/handler/README.md", "w").write("the HTTP layer moved to internal/transport\n")
print("APPLIED")
PYEOF

cat > "$VIO_DIR/8f_an_error_code_through_an_aliased_util.py" <<'PYEOF'
# An error code written as a literal, through a util package imported under
# another name.
#
# The guardrail looked for a receiver NAMED "util", so a file that called
# the package "u" was invisible to it.
path = "internal/handler/dashboard.go"
original = open(path).read()
source = original
source = source.replace(
    '\t"github.com/hellodeveye/postdare-go/internal/util"',
    '\tu "github.com/hellodeveye/postdare-go/internal/util"',
)
source = source.replace("util.", "u.")
source = source.replace(
    "func (h *Handler) DashboardSummary(c *gin.Context) {",
    "func (h *Handler) DashboardSummary(c *gin.Context) {\n"
    '\tu.Error(c, 400, "INVALID_PAYLOAD", "leaked through an alias", nil)',
)
if source == original:
    print("NOT APPLIED: the text this violation targets is gone")
else:
    print("APPLIED")
    open(path, "w").write(source)
PYEOF

# ---------------------------------------------------------------------------
# The cases.
# ---------------------------------------------------------------------------

# The working tree is copied aside before the first violation, so every
# restore puts the files back exactly as they were.
snapshot

run_case 1a_handler_holds_a_database_handle \
  TestHandlerDoesNotReachTheDatabase \
  "$VIO_DIR/1a_handler_holds_a_database_handle.py"

run_case 1b_handler_runs_a_query_through_a_helper \
  TestHandlerDoesNotReachTheDatabase \
  "$VIO_DIR/1b_handler_runs_a_query_through_a_helper.py"

run_case 1c_handler_queries_through_the_service_handle \
  TestHandlerDoesNotReachTheDatabase \
  "$VIO_DIR/1c_handler_queries_through_the_service_handle.py"

run_case 2a_app_layer_imports_the_http_layer \
  TestAppLayersDoNotImportTheTransportOrTheWiring \
  "$VIO_DIR/2a_app_layer_imports_the_http_layer.py"

run_case 2b_app_layer_imports_the_composition_root \
  TestAppLayersDoNotImportTheTransportOrTheWiring \
  "$VIO_DIR/2b_app_layer_imports_the_composition_root.py"

run_case 3_app_layers_import_each_other \
  TestAppLayersDoNotImportEachOther \
  "$VIO_DIR/3_app_layers_import_each_other.py"

run_case 3b_the_app_layer_exception_goes_stale \
  TestAppLayerPairExceptionsStillMatchTheirImports \
  "$VIO_DIR/3b_the_app_layer_exception_goes_stale.py"

run_case 4_handler_holds_the_composition_root \
  TestHandlerHoldsOnlyLayersAndSharedPieces \
  "$VIO_DIR/4_handler_holds_the_composition_root.py"

run_case 4b_the_service_call_exception_goes_stale \
  TestServiceCallExceptionsStillMatchTheirCalls \
  "$VIO_DIR/4b_the_service_call_exception_goes_stale.py"

run_case 5_an_error_code_written_outside_internal \
  TestErrorCodesAreNamedNotWritten \
  "$VIO_DIR/5_an_error_code_written_outside_internal.py"

run_case 6_an_error_code_passed_through_a_variable \
  TestEveryErrorCodeIsAnApierrConstant \
  "$VIO_DIR/6_an_error_code_passed_through_a_variable.py"

run_case 7_a_rule_whose_subject_is_gone \
  TestAppLayersDoNotImportTheTransportOrTheWiring \
  "$VIO_DIR/7_a_rule_whose_subject_is_gone.py"

run_case 8a_a_helper_struct_vouches_for_the_handlers_field \
  TestHandlerHoldsOnlyLayersAndSharedPieces \
  "$VIO_DIR/8a_a_helper_struct_vouches_for_the_handlers_field.py"

run_case 8b_the_handler_queries_with_a_method_the_list_does_not_name \
  TestHandlerDoesNotReachTheDatabase \
  "$VIO_DIR/8b_the_handler_queries_with_a_method_the_list_does_not_name.py"

run_case 8c_an_app_layer_imports_a_subpackage_of_the_transport \
  TestAppLayersDoNotImportTheTransportOrTheWiring \
  "$VIO_DIR/8c_an_app_layer_imports_a_subpackage_of_the_transport.py"

run_case 8d_an_app_layer_reaches_another_through_a_middleman \
  TestAppLayersDoNotImportEachOther \
  "$VIO_DIR/8d_an_app_layer_reaches_another_through_a_middleman.py"

run_case 8e_the_rule_survives_the_subject_being_renamed \
  TestAppLayersDoNotImportTheTransportOrTheWiring \
  "$VIO_DIR/8e_the_rule_survives_the_subject_being_renamed.py"

run_case 8f_an_error_code_through_an_aliased_util \
  TestErrorCodesAreNamedNotWritten \
  "$VIO_DIR/8f_an_error_code_through_an_aliased_util.py"


rm -rf "$VIO_DIR"
restore

banner "THE WHOLE SUITE, AFTER EVERY RESTORE"
go vet ./... && echo "vet: ok"
go test -count=1 ./... 2>&1 | grep -v "no test files"
echo ""
echo "git status of the files this script touched (must be as it was before):"
git status --short -- "${TOUCHED[@]}"

banner "RESULT"
echo "cases run:    $CASES_RUN"
echo "cases failed: $CASES_FAILED"
if [ "$CASES_FAILED" -ne 0 ]; then
  echo ""
  echo "THE PROOF FAILED: a guardrail did not behave as it claims."
  exit 1
fi
echo ""
echo "Every guardrail went red on a deliberate violation and came back green"
echo "after the restore. The recorded output is in $OUT"
