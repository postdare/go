import * as Dialog from "@radix-ui/react-dialog";

import type { Issue } from "../../api/types";
import { Button } from "../ui/button";
import { DialogShell } from "../ui/dialog";

/** Confirms deleting one issue from the board.
 *
 *  Deleting takes the description and any screenshots pasted into it with it,
 *  and the API has no undo, so the card's menu asks here rather than acting on
 *  a mis-aimed click -- unlike the issue page, where Delete is a deliberate
 *  second step of its own.
 */
export function DeleteIssueDialog({
  issue,
  open,
  pending,
  onCancel,
  onConfirm
}: {
  issue: Issue;
  open: boolean;
  pending: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <DialogShell
      open={open}
      onClose={onCancel}
      title={`Delete ${issue.identifier}?`}
      description={
        <>
          <span className="text-ink">“{issue.title}”</span> is removed from the board, together with its description
          and any images in it. This cannot be undone.
        </>
      }
      footer={
        <>
          <Dialog.Close asChild>
            <Button variant="ghost" size="sm">
              Cancel
            </Button>
          </Dialog.Close>
          <Button variant="danger" size="sm" onClick={onConfirm} disabled={pending}>
            {pending ? "Deleting…" : "Delete issue"}
          </Button>
        </>
      }
    />
  );
}
