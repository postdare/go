import { useEffect, useMemo, useRef, useState } from "react";
import { Check, ChevronDown, Loader2, Rocket } from "lucide-react";

import { listProjectBranches } from "../api/postdareGo";
import type { Project } from "../api/types";
import { Button } from "./ui/button";
import { DialogShell } from "./ui/dialog";

type RefType = "branch" | "tag";

type Props = {
  project: Project;
  open: boolean;
  onClose: () => void;
  /** Called with the selected ref. When branch listing failed the caller gets
   *  undefined, meaning "use the project default branch" -- but the dialog has
   *  already surfaced the failure and the default branch to the user. */
  onDeploy: (branch?: string) => void;
};

/** 运行配置 dialog: pick which branch (or tag) a manual deploy should target.
 *  The branch list comes from the repository; a failed fetch is surfaced to the
 *  user instead of silently falling back to the project default branch. */
export function DeployRunDialog({ project, open, onClose, onDeploy }: Props) {
  const [refType, setRefType] = useState<RefType>("branch");
  const [selected, setSelected] = useState<string>(project.branch);
  const [refs, setRefs] = useState<string[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | undefined>();

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    setLoading(true);
    setError(undefined);
    setSelected(project.branch);
    listProjectBranches(project.id, refType)
      .then((res) => {
        if (cancelled) return;
        const list = res.data ?? [];
        setRefs(list);
        // Keep the current selection when it is a valid ref of this kind;
        // otherwise reset to the first ref (or empty) so a branch name is never
        // carried over and sent as a tag (or vice versa).
        setSelected((prev) => (list.includes(prev) ? prev : (list[0] ?? "")));
      })
      .catch((err: Error) => {
        if (cancelled) return;
        setRefs([]);
        setError(err.message);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, project.id, project.branch, refType]);

  const sourceLabel = project.repo_url?.trim() || `${project.name} (${project.project_key})`;
  const listFailed = !loading && Boolean(error);

  return (
    <DialogShell
      open={open}
      onClose={onClose}
      title="运行配置"
      description="选择本次部署要使用的分支或标签。"
      width={640}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose}>
            取消
          </Button>
          <Button
            variant="primary"
            size="sm"
            disabled={loading}
            onClick={() => onDeploy(listFailed || !selected ? undefined : selected)}
          >
            <Rocket className="h-3.5 w-3.5" />
            部署
          </Button>
        </>
      }
    >
      <div className="flex items-end gap-3">
        <div className="min-w-0 flex-1">
          <span className="block text-xs font-medium text-muted">代码源</span>
          <div
            className="mt-2 flex h-9 items-center rounded-md border border-border bg-background px-3 text-sm text-ink"
            title={sourceLabel}
          >
            <span className="truncate">{sourceLabel}</span>
          </div>
        </div>
        <div>
          <span className="block text-xs font-medium text-muted">分支/标签</span>
          <select
            className="mt-2 h-9 rounded-md border border-border bg-background px-2 text-sm text-ink outline-none focus:border-primary"
            value={refType}
            disabled={loading}
            onChange={(event) => setRefType(event.target.value as RefType)}
          >
            <option value="branch">分支</option>
            <option value="tag">标签</option>
          </select>
        </div>
        <div className="w-48">
          <span className="block text-xs font-medium text-muted">{refType === "branch" ? "部署分支" : "部署标签"}</span>
          <div className="mt-2">
            {loading ? (
              <div className="flex h-9 items-center gap-2 rounded-md border border-border bg-background px-3 text-sm text-muted">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                加载分支列表…
              </div>
            ) : (
              <SearchSelect
                options={refs}
                value={selected}
                disabled={listFailed || refs.length === 0}
                placeholder={listFailed ? "分支列表不可用" : refs.length === 0 ? "仓库没有可用的分支" : "选择分支"}
                onChange={setSelected}
              />
            )}
          </div>
        </div>
      </div>
      {listFailed ? (
        <p className="rounded-md border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">
          无法从仓库拉取{refType === "branch" ? "分支" : "标签"}列表：{error}
          <span className="mt-1 block text-muted">
            将使用项目默认分支 <span className="font-mono text-ink">{project.branch}</span> 部署。
          </span>
        </p>
      ) : null}
    </DialogShell>
  );
}

/** A searchable single-select dropdown. The trigger shows the current value; on
 *  open an input filters the options and the list below narrows as the user
 *  types. Clicking outside closes it. */
function SearchSelect({
  options,
  value,
  onChange,
  disabled,
  placeholder
}: {
  options: string[];
  value: string;
  onChange: (next: string) => void;
  disabled?: boolean;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const containerRef = useRef<HTMLDivElement>(null);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter((option) => option.toLowerCase().includes(q));
  }, [options, query]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [open]);

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        disabled={disabled}
        onClick={() => {
          setOpen((prev) => !prev);
          setQuery("");
        }}
        className="flex h-9 w-full items-center justify-between rounded-md border border-border bg-background px-3 text-sm text-ink outline-none transition-colors focus:border-primary focus:ring-2 focus:ring-primary/30 disabled:cursor-not-allowed disabled:opacity-50"
      >
        <span className={value ? "" : "text-muted"}>{value || placeholder || "选择"}</span>
        <ChevronDown className={`h-4 w-4 text-muted transition-transform ${open ? "rotate-180" : ""}`} />
      </button>
      {open ? (
        <div className="absolute left-0 right-0 top-full z-10 mt-1 overflow-hidden rounded-md border border-border bg-surface shadow-lg">
          <input
            autoFocus
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="搜索分支…"
            className="h-8 w-full border-b border-border bg-background px-3 text-sm text-ink outline-none placeholder:text-muted"
          />
          <ul className="max-h-56 overflow-auto">
            {filtered.length === 0 ? (
              <li className="px-3 py-2 text-xs text-muted">无匹配项</li>
            ) : (
              filtered.map((option) => (
                <li key={option}>
                  <button
                    type="button"
                    onClick={() => {
                      onChange(option);
                      setOpen(false);
                    }}
                    className="flex w-full items-center justify-between px-3 py-2 text-left text-sm text-ink hover:bg-surface-2"
                  >
                    <span className="truncate">{option}</span>
                    {option === value ? <Check className="h-4 w-4 shrink-0 text-primary" /> : null}
                  </button>
                </li>
              ))
            )}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
