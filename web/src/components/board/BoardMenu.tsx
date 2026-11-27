import { useState } from "react";
import { useNavigate } from "react-router-dom";
import * as Dialog from "@radix-ui/react-dialog";
import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Archive, ArchiveRestore, MoreHorizontal, Pencil, Trash2 } from "lucide-react";

import { deleteBoard, updateBoard } from "../../api/postdareGo";
import type { Board } from "../../api/types";
import { cn } from "../../lib/utils";
import { useAuthStore } from "../../store/auth";
import { toast } from "../../store/toast";
import { Button } from "../ui/button";
import { DialogShell } from "../ui/dialog";
import { menuContentClass, menuItemClass, menuSeparatorClass } from "../ui/menu";
import { BoardSettingsDialog } from "./BoardSettingsDialog";

/** Everything you can do to a board rather than on it: rename it, retire it,
 *  or remove it. They live behind one menu because all three are rare next to
 *  filing an issue, which is what the header's other buttons are for. */
export function BoardMenu({ board }: { board: Board }) {
  const token = useAuthStore((state) => state.token);
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [editing, setEditing] = useState(false);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const archived = Boolean(board.archived_at);

  const archive = useMutation({
    mutationFn: (next: boolean) => updateBoard(board.id, { archived: next }, token),
    onSuccess: (_result, next) => {
      queryClient.invalidateQueries({ queryKey: ["board", String(board.id)] });
      queryClient.invalidateQueries({ queryKey: ["boards"] });
      toast(next ? "Board archived" : "Board restored");
      // An archived board is gone from the index, so staying on it would leave
      // you somewhere you can no longer navigate back to.
      if (next) navigate("/boards");
    },
    onError: (error: Error) => toast(error.message, "danger")
  });

  const remove = useMutation({
    mutationFn: () => deleteBoard(board.id, token),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["boards"] });
      toast("Board deleted");
      navigate("/boards");
    },
    onError: (error: Error) => {
      setConfirmingDelete(false);
      toast(error.message, "danger");
    }
  });

  return (
    <>
      <DropdownMenu.Root>
        <DropdownMenu.Trigger asChild>
          <Button variant="ghost" size="sm" aria-label="Board menu">
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </DropdownMenu.Trigger>
        <DropdownMenu.Portal>
          <DropdownMenu.Content align="end" sideOffset={6} className={menuContentClass}>
            <DropdownMenu.Item className={menuItemClass} onSelect={() => setEditing(true)}>
              <Pencil className="h-3.5 w-3.5 text-muted" aria-hidden />
              Board settings
            </DropdownMenu.Item>
            <DropdownMenu.Item className={menuItemClass} onSelect={() => archive.mutate(!archived)}>
              {archived ? (
                <ArchiveRestore className="h-3.5 w-3.5 text-muted" aria-hidden />
              ) : (
                <Archive className="h-3.5 w-3.5 text-muted" aria-hidden />
              )}
              {archived ? "Restore board" : "Archive board"}
            </DropdownMenu.Item>
            <DropdownMenu.Separator className={menuSeparatorClass} />
            <DropdownMenu.Item
              className={cn(menuItemClass, "text-danger data-[highlighted]:bg-danger/10")}
              onSelect={() => setConfirmingDelete(true)}
            >
              <Trash2 className="h-3.5 w-3.5" aria-hidden />
              Delete board
            </DropdownMenu.Item>
          </DropdownMenu.Content>
        </DropdownMenu.Portal>
      </DropdownMenu.Root>

      {editing ? <BoardSettingsDialog board={board} open onClose={() => setEditing(false)} /> : null}

      <DialogShell
        open={confirmingDelete}
        onClose={() => setConfirmingDelete(false)}
        title={`Delete ${board.name}?`}
        description={
          <>
            The board and its key <span className="font-mono text-ink">{board.key}</span> are gone for good, and
            nothing will resolve {board.key}-1 afterwards. A board that still has issues cannot be deleted — archive
            it instead to keep them readable.
          </>
        }
        footer={
          <>
            <Dialog.Close asChild>
              <Button variant="ghost" size="sm">
                Cancel
              </Button>
            </Dialog.Close>
            <Button variant="danger" size="sm" disabled={remove.isPending} onClick={() => remove.mutate()}>
              {remove.isPending ? "Deleting…" : "Delete board"}
            </Button>
          </>
        }
      />
    </>
  );
}
