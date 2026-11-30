/**
 * 工单快捷分享的纯逻辑：构造 Archery 网页端的工单详情直链。
 *
 * 插件 UI 跑在 sandbox iframe，不能可靠打开外链；分享落地为复制详情直链，
 * 由剪贴板桥 `writeClipboard()` 负责写入。本模块只负责 URL 构造。
 */

/**
 * 构造 SQL 上线工单详情直链：`{baseURL}/detail/{workflowId}/`。
 * @returns 可用的绝对 URL；baseURL 或工单号无效时返回空串。
 */
function shareRoot(baseURL: string): string {
  return baseURL.trim().replace(/\/+$/, "");
}

export function buildWorkflowShareUrl(baseURL: string, workflowId: number): string {
  const root = shareRoot(baseURL);
  if (!root || !Number.isInteger(workflowId) || workflowId <= 0) return "";
  return `${root}/detail/${workflowId}/`;
}

/**
 * 构造查询权限申请工单详情直链：`{baseURL}/queryapplydetail/{applyId}/`。
 * @returns 可用的绝对 URL；baseURL 或申请单号无效时返回空串。
 */
export function buildPrivilegeShareUrl(baseURL: string, applyId: number): string {
  const root = shareRoot(baseURL);
  if (!root || !Number.isInteger(applyId) || applyId <= 0) return "";
  return `${root}/queryapplydetail/${applyId}/`;
}

/**
 * 构造待办审批入口直链：`{baseURL}/workflow/{auditId}/`，由 Archery 302 到实际详情。
 * 待办行只有 auditId，这条入口对 SQL 上线 / 权限申请 / 数据归档都成立。
 * @returns 可用的绝对 URL；baseURL 或审批号无效时返回空串。
 */
export function buildTodoShareUrl(baseURL: string, auditId: number): string {
  const root = shareRoot(baseURL);
  if (!root || !Number.isInteger(auditId) || auditId <= 0) return "";
  return `${root}/workflow/${auditId}/`;
}

/**
 * 构造工单名称上的悬浮提示：保留标题，另起一行给出工单直链。
 * @returns 链接为空时只返回标题；标题为空时只返回链接。
 */
export function buildShareTooltip(title: string, url: string): string {
  const label = title.trim();
  if (!url) return label;
  return label ? `${label}\n${url}` : url;
}
