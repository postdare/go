import { apiRequest, sessionToken, withQuery } from "./client";
import type {
  Board,
  BoardUser,
  DashboardSummary,
  DataResponse,
  DeployTask,
  Issue,
  IssueComment,
  IssueMetadata,
  IssuePriority,
  IssueStatus,
  ListResponse,
  Project,
  Report,
  User,
  WebhookEvent
} from "./types";

/** What a board can be changed to. Every field is optional: the server reads
 *  an absent field as "not part of this edit", so a patch carries only what
 *  changed.
 *
 *  `clear_project` is how a board is unlinked: a null project_id on its own
 *  reads as "not mentioned", not as "no project". */
export interface BoardPatch {
  name?: string;
  description?: string;
  project_id?: number | null;
  clear_project?: boolean;
  archived?: boolean;
}

/** What a board is created with. */
export interface BoardCreate {
  name: string;
  key: string;
  description?: string;
  project_id?: number | null;
}

/** What an issue can be changed to. */
export interface IssuePatch {
  title?: string;
  description?: string;
  status?: IssueStatus;
  priority?: IssuePriority;
  labels?: string[];
  assignee_id?: number | null;
  clear_assignee?: boolean;
}

/** What an issue is created with. */
export interface IssueCreate {
  title: string;
  description?: string;
  status?: IssueStatus;
  priority?: IssuePriority;
  labels?: string[];
  assignee_id?: number | null;
  clear_assignee?: boolean;
}

/** The order a card was dropped in, named by the cards it landed between, so
 *  the server resolves the drop even if the board changed while it was in
 *  flight. */
export interface IssueMove {
  status: IssueStatus;
  after_id?: number;
  before_id?: number;
}

export function login(username: string, password: string) {
  return apiRequest<DataResponse<{ token: string; user: User }>>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password })
  });
}

export function changePassword(oldPassword: string, newPassword: string) {
  return apiRequest<DataResponse<{ ok: boolean }>>("/api/v1/auth/password", {
    method: "PUT",
    body: JSON.stringify({ old_password: oldPassword, new_password: newPassword })
  });
}

export function dashboardSummary() {
  return apiRequest<DataResponse<DashboardSummary>>("/api/v1/dashboard/summary");
}

export function recentDeployTasks() {
  return apiRequest<DataResponse<DeployTask[]>>("/api/v1/dashboard/recent-deploy-tasks");
}

export function listProjects() {
  return apiRequest<ListResponse<Project>>("/api/v1/projects");
}

export function getProject(id: string | number) {
  return apiRequest<DataResponse<Project>>(`/api/v1/projects/${id}`);
}

export function createProject(payload: Partial<Project>) {
  return apiRequest<DataResponse<Project>>("/api/v1/projects", { method: "POST", body: JSON.stringify(payload) });
}

export function updateProject(id: string | number, payload: Partial<Project>) {
  return apiRequest<DataResponse<Project>>(`/api/v1/projects/${id}`, { method: "PATCH", body: JSON.stringify(payload) });
}

export function deleteProject(id: string | number) {
  return apiRequest<void>(`/api/v1/projects/${id}`, { method: "DELETE" });
}

export function triggerDeploy(id: string | number, branch?: string) {
  return apiRequest<DataResponse<DeployTask>>(`/api/v1/projects/${id}/deploy-tasks`, { method: "POST", body: JSON.stringify(branch ? { branch } : {}) });
}

export function triggerRollback(id: string | number) {
  return apiRequest<DataResponse<DeployTask>>(`/api/v1/projects/${id}/rollback-tasks`, { method: "POST", body: JSON.stringify({}) });
}

export function listProjectBranches(id: string | number, refType: "branch" | "tag" = "branch") {
  return apiRequest<ListResponse<string>>(withQuery(`/api/v1/projects/${id}/branches`, { ref_type: refType }));
}

export function listDeployTasks(params: Record<string, string | number | undefined> = {}) {
  return apiRequest<ListResponse<DeployTask>>(withQuery("/api/v1/deploy-tasks", params));
}

export function getDeployTask(id: string | number) {
  return apiRequest<DataResponse<DeployTask>>(`/api/v1/deploy-tasks/${id}`);
}

/** Stops a deployment that is still running. */
export function cancelDeployTask(id: string | number) {
  return apiRequest<DataResponse<DeployTask>>(`/api/v1/deploy-tasks/${id}/cancel`, { method: "POST", body: JSON.stringify({}) });
}

export function listDeployTaskReports(id: string | number) {
  return apiRequest<DataResponse<Report[]>>(`/api/v1/deploy-tasks/${id}/reports`);
}

export function getReport(id: string | number) {
  return apiRequest<DataResponse<Report>>(`/api/v1/reports/${id}`);
}

/** Reads a report through a share link rather than through the session, so a
 *  reader with no account can open it and a revoked link stops working. The
 *  session's token is left out on purpose: the share token is the credential
 *  here, and sending another one would let a signed-in reader reach a report
 *  the link no longer opens. */
export function getPublicReport(id: string | number, reportToken: string) {
  return apiRequest<DataResponse<Report>>(`/api/v1/public/reports/${id}`, { headers: { "X-Report-Token": reportToken } }, null);
}

export function getDeployLog(id: string | number, lines = 500) {
  return apiRequest<DataResponse<{ log: string }>>(`/api/v1/deploy-tasks/${id}/logs?lines=${lines}`);
}

export function getAppLog(projectID: string | number, lines = 500) {
  return apiRequest<DataResponse<{ log: string }>>(`/api/v1/projects/${projectID}/app-logs?lines=${lines}`);
}

export function listWebhookEvents() {
  return apiRequest<ListResponse<WebhookEvent>>("/api/v1/webhook-events");
}

export function getSettings() {
  return apiRequest<DataResponse<Record<string, unknown>>>("/api/v1/settings");
}

export function listBoards(params: { archived?: boolean } = {}) {
  const path = params.archived ? withQuery("/api/v1/boards", { archived: "true" }) : "/api/v1/boards";
  return apiRequest<DataResponse<Board[]>>(path);
}

export function getBoard(id: string | number) {
  return apiRequest<DataResponse<Board>>(`/api/v1/boards/${id}`);
}

export function createBoard(payload: BoardCreate) {
  return apiRequest<DataResponse<Board>>("/api/v1/boards", { method: "POST", body: JSON.stringify(payload) });
}

export function updateBoard(id: string | number, payload: BoardPatch) {
  return apiRequest<DataResponse<Board>>(`/api/v1/boards/${id}`, { method: "PATCH", body: JSON.stringify(payload) });
}

export function deleteBoard(id: string | number) {
  return apiRequest<void>(`/api/v1/boards/${id}`, { method: "DELETE" });
}

export function listBoardIssues(id: string | number, params: Record<string, string | number | undefined> = {}) {
  return apiRequest<DataResponse<Issue[]>>(withQuery(`/api/v1/boards/${id}/issues`, params));
}

export function createIssue(boardID: string | number, payload: IssueCreate) {
  return apiRequest<DataResponse<Issue>>(`/api/v1/boards/${boardID}/issues`, { method: "POST", body: JSON.stringify(payload) });
}

export function getIssue(id: string | number) {
  return apiRequest<DataResponse<Issue>>(`/api/v1/issues/${id}`);
}

/** `init` carries the odd request-level flag the autosave needs -- keepalive,
 *  so an edit sent as the page closes is not cancelled with the document. */
export function updateIssue(id: string | number, payload: IssuePatch, init: RequestInit = {}) {
  return apiRequest<DataResponse<Issue>>(`/api/v1/issues/${id}`, { ...init, method: "PATCH", body: JSON.stringify(payload) });
}

export function deleteIssue(id: string | number) {
  return apiRequest<void>(`/api/v1/issues/${id}`, { method: "DELETE" });
}

/** Places a dragged card by naming the cards it was dropped between, so the
 *  server resolves the drop even if the board changed while it was in flight. */
export function moveIssue(id: string | number, payload: IssueMove) {
  return apiRequest<DataResponse<Issue>>(`/api/v1/issues/${id}/move`, { method: "POST", body: JSON.stringify(payload) });
}

export function listBoardUsers() {
  return apiRequest<DataResponse<BoardUser[]>>("/api/v1/users");
}

export function listIssueComments(issueID: string | number) {
  return apiRequest<DataResponse<IssueComment[]>>(`/api/v1/issues/${issueID}/comments`);
}

export function createIssueComment(issueID: string | number, body: string) {
  return apiRequest<DataResponse<IssueComment>>(`/api/v1/issues/${issueID}/comments`, {
    method: "POST",
    body: JSON.stringify({ body })
  });
}

export function updateIssueComment(commentID: string | number, body: string) {
  return apiRequest<DataResponse<IssueComment>>(`/api/v1/issue-comments/${commentID}`, {
    method: "PATCH",
    body: JSON.stringify({ body })
  });
}

export function deleteIssueComment(commentID: string | number) {
  return apiRequest<void>(`/api/v1/issue-comments/${commentID}`, { method: "DELETE" });
}

export interface UploadedAttachment {
  id: number;
  filename: string;
  content_type: string;
  size: number;
  /** The markdown src for the image, e.g. /api/v1/attachments/12. */
  url: string;
}

/** Uploads one image. multipart, so it does not go through apiRequest, which
 *  sets a JSON content type. */
export async function uploadAttachment(file: File) {
  const body = new FormData();
  body.append("file", file);
  const headers = new Headers();
  const token = sessionToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const res = await fetch("/api/v1/attachments", { method: "POST", body, headers });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(json?.error?.message ?? `Upload failed with ${res.status}`);
  return (json as DataResponse<UploadedAttachment>).data;
}

/** Fetches an attachment as a blob. Attachments are behind the same auth as
 *  everything else, and an <img src> cannot carry an Authorization header, so
 *  the bytes are fetched here and handed to the tag as an object URL rather
 *  than putting a token into the markdown where it would be saved and shared. */
export async function fetchAttachmentBlob(url: string) {
  const headers = new Headers();
  const token = sessionToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const res = await fetch(url, { headers });
  if (!res.ok) throw new Error(`Attachment failed to load (${res.status})`);
  return res.blob();
}

export function listBoardLabels(id: string | number) {
  return apiRequest<DataResponse<string[]>>(`/api/v1/boards/${id}/labels`);
}

/** What the server will accept as an issue's status and priority.
 *
 *  The frontend keeps its own copy of these -- the board's columns must render
 *  before any request answers, and their order must not depend on map
 *  iteration -- so the copy can drift from the server's. This is how the drift
 *  is caught: `assertIssueMetaMatches` compares the two once, in development. */
export function issueMetadata() {
  return apiRequest<DataResponse<IssueMetadata>>("/api/v1/issues/meta");
}
