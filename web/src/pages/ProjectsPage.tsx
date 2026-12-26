import { useState } from "react";
import { Loader2, Rocket, Settings } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { listProjects, triggerDeploy } from "../api/postdareGo";
import type { Project } from "../api/types";
import { DeployRunDialog } from "../components/DeployRunDialog";
import { PageHeader } from "../components/PageHeader";
import { Badge, booleanTone } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent } from "../components/ui/card";
import { Table, Td, Th } from "../components/ui/table";
import { formatDate } from "../lib/utils";

export function ProjectsPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [deployTarget, setDeployTarget] = useState<Project | null>(null);
  const projects = useQuery({ queryKey: ["projects"], queryFn: () => listProjects() });
  const deploy = useMutation({
    mutationFn: ({ id, branch }: { id: number; branch?: string }) => triggerDeploy(id, branch),
    onSuccess: (res) => {
      queryClient.invalidateQueries({ queryKey: ["deploy-tasks"] });
      queryClient.invalidateQueries({ queryKey: ["projects"] });
      setDeployTarget(null);
      navigate(`/deploy-tasks/${res.data.id}`);
    }
  });

  const openDeployDialog = (project: Project) => setDeployTarget(project);

  return (
    <>
      <PageHeader title="Projects" actions={<Button variant="primary" onClick={() => navigate("/projects/new")}>New project</Button>} />
      <Card>
        <CardContent className="p-0">
          <div className="hidden overflow-x-auto md:block">
            <Table>
              <thead>
                <tr>
                  <Th>Name</Th>
                  <Th>Provider</Th>
                  <Th>Branch</Th>
                  <Th>Auto deploy</Th>
                  <Th>Updated</Th>
                  <Th>Actions</Th>
                </tr>
              </thead>
              <tbody>
                {(projects.data?.data ?? []).map((project) => (
                  <tr key={project.id} className="hover:bg-surface-2/70">
                    <Td>
                      <Link className="font-medium text-primary hover:underline" to={`/projects/${project.id}`}>
                        {project.name}
                      </Link>
                      <div className="text-xs text-muted">{project.project_key}</div>
                    </Td>
                    <Td>{project.git_provider}</Td>
                    <Td>{project.branch}</Td>
                    <Td>
                      <Badge tone={booleanTone(project.auto_deploy_enabled)}>{project.auto_deploy_enabled ? "enabled" : "disabled"}</Badge>
                    </Td>
                    <Td>{formatDate(project.updated_at)}</Td>
                    <Td>
                      <div className="flex items-center gap-2">
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => openDeployDialog(project)}
                          disabled={deploy.isPending && deploy.variables?.id === project.id}
                        >
                          {deploy.isPending && deploy.variables?.id === project.id ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Rocket className="h-3.5 w-3.5" />
                          )}
                          Deploy
                        </Button>
                        <Button size="icon" variant="ghost" aria-label="Project settings" onClick={() => navigate(`/projects/${project.id}/settings`)}>
                          <Settings className="h-4 w-4" />
                        </Button>
                        {deploy.isError && deploy.variables?.id === project.id && (
                          <span className="text-xs text-danger">{(deploy.error as Error)?.message ?? "Deploy failed"}</span>
                        )}
                      </div>
                    </Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
          <div className="divide-y divide-border md:hidden">
            {(projects.data?.data ?? []).map((project) => (
              <div key={project.id} className="p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <Link className="block truncate font-medium text-primary hover:underline" to={`/projects/${project.id}`}>
                      {project.name}
                    </Link>
                    <div className="truncate text-xs text-muted">{project.project_key}</div>
                  </div>
                  <Badge tone={booleanTone(project.auto_deploy_enabled)}>{project.auto_deploy_enabled ? "enabled" : "disabled"}</Badge>
                </div>
                <div className="mt-2 text-xs text-muted">
                  {project.git_provider} · {project.branch} · Updated {formatDate(project.updated_at)}
                </div>
                <div className="mt-3 flex items-center gap-2">
                  <Button
                    size="sm"
                    variant="secondary"
                    className="flex-1"
                    onClick={() => openDeployDialog(project)}
                    disabled={deploy.isPending && deploy.variables?.id === project.id}
                  >
                    {deploy.isPending && deploy.variables?.id === project.id ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Rocket className="h-3.5 w-3.5" />
                    )}
                    Deploy
                  </Button>
                  <Button size="icon" variant="ghost" aria-label="Project settings" onClick={() => navigate(`/projects/${project.id}/settings`)}>
                    <Settings className="h-4 w-4" />
                  </Button>
                </div>
                {deploy.isError && deploy.variables?.id === project.id && (
                  <div className="mt-2 text-xs text-danger">{(deploy.error as Error)?.message ?? "Deploy failed"}</div>
                )}
              </div>
            ))}
          </div>
        </CardContent>
      </Card>

      <DeployRunDialog
        project={deployTarget ?? ({ id: 0, branch: "" } as Project)}
        open={deployTarget !== null}
        onClose={() => setDeployTarget(null)}
        onDeploy={(branch) => {
          if (deployTarget) {
            deploy.mutate({ id: deployTarget.id, branch });
          }
        }}
      />
    </>
  );
}
