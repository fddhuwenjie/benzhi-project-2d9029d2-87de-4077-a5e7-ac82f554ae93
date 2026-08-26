const state = { rounds: [], overview: null, selected: null, detail: null, filter: "all", query: { keyword: "", status: "", role: "", overdue: false } };
const $ = (selector) => document.querySelector(selector);
const labels = {
  draft: "草拟", published: "已发布", awaiting_confirmation: "待偏差确认",
  remediation: "处置中", awaiting_review: "待复核", closed: "已关闭"
};

document.addEventListener("DOMContentLoaded", () => {
  $("#new-round").addEventListener("click", openCreate);
  $("#empty-create").addEventListener("click", openCreate);
  document.querySelectorAll("[data-close]").forEach((button) => button.addEventListener("click", () => $("#create-dialog").close()));
  $("#create-form").addEventListener("submit", createRound);
  document.querySelectorAll(".filter").forEach((button) => button.addEventListener("click", () => setFilter(button.dataset.filter)));
  ["keyword-filter", "status-filter", "role-filter", "overdue-filter"].forEach((id) => $("#" + id).addEventListener("change", applyQuery));
  $("#keyword-filter").addEventListener("keydown", (event) => { if (event.key === "Enter") applyQuery(); });
  loadRounds();
});

async function api(path, options = {}) {
  const response = await fetch(path, { ...options, headers: options.body ? { "Content-Type": "application/json" } : {} });
  const body = await response.json().catch(() => ({ error: "服务返回了无法识别的响应" }));
  if (!response.ok) {
    const fieldText = body.fields ? Object.values(body.fields).join("；") : "";
    const error = new Error(fieldText || body.error || `请求失败 (${response.status})`);
    error.code = body.code;
    throw error;
  }
  return body;
}

async function loadRounds(selectID) {
  try {
    const params = new URLSearchParams();
    Object.entries(state.query).forEach(([key, value]) => { if (value) params.set(key, String(value)); });
    const body = await api(`/api/rounds${params.toString() ? "?" + params.toString() : ""}`);
    state.rounds = body.rounds || [];
    state.overview = body.overview || null;
    renderList();
    const id = selectID || state.selected || state.rounds[0]?.id;
    if (id) await selectRound(id);
    $("#connection").classList.remove("offline");
  } catch (error) {
    $("#connection").classList.add("offline");
    $("#connection").lastChild.textContent = "服务连接异常";
    toast(error.message);
  }
}

function applyQuery() {
  state.query = { keyword: $("#keyword-filter").value.trim(), status: $("#status-filter").value, role: $("#role-filter").value, overdue: $("#overdue-filter").checked };
  loadRounds(state.selected);
}

function setFilter(filter) {
  state.filter = filter;
  document.querySelectorAll(".filter").forEach((button) => button.classList.toggle("active", button.dataset.filter === filter));
  renderList();
}

function renderList() {
  const visible = state.rounds.filter((round) => state.filter === "all" || (state.filter === "closed" ? round.status === "closed" : round.status !== "closed"));
  const overview = state.overview;
  $("#round-count").textContent = overview ? `${overview.total} 个记录 · 逾期提交 ${overview.overdue_submissions} · 逾期措施 ${overview.overdue_actions}` : `${state.rounds.length} 个记录`;
  $("#round-list").innerHTML = visible.length ? visible.map((round) => `
    <button class="round-item ${round.id === state.selected ? "active" : ""}" data-id="${escapeHTML(round.id)}">
      <div class="round-top"><strong>${escapeHTML(round.title)}</strong><span class="mini-status">${labels[round.status] || round.status}</span></div>
      <p>${escapeHTML(round.analyte)} · ${escapeHTML(round.sample_code)}</p>
      <small>修订号 ${round.revision}</small>
    </button>`).join("") : `<div class="readonly">当前筛选条件下没有轮次</div>`;
  document.querySelectorAll(".round-item").forEach((item) => item.addEventListener("click", () => selectRound(item.dataset.id)));
}

async function selectRound(id) {
  try {
    state.detail = await api(`/api/rounds/${encodeURIComponent(id)}`);
    state.selected = id;
    renderList();
    renderDetail();
  } catch (error) { showAlert(error.message); }
}

function renderDetail() {
  const view = state.detail;
  const round = view.round;
  $("#empty-state").classList.add("hidden");
  $("#detail").classList.remove("hidden");
  $("#detail-code").textContent = round.sample_code;
  $("#detail-title").textContent = round.title;
  $("#detail-meta").textContent = `${round.analyte} · 建立于 ${formatTime(round.created_at)}`;
  $("#detail-status").textContent = labels[round.status] || round.status;
  $("#revision").textContent = `当前修订号 ${round.revision}`;
  $("#summary-strip").innerHTML = summaryCells(round);
  $("#todos").innerHTML = view.todos.length ? view.todos.map((todo) => `
    <div class="todo"><span class="todo-marker"></span><div><strong>${escapeHTML(todo.role)}</strong><p>${escapeHTML(todo.action)}</p></div></div>`).join("") : `<div class="readonly">业务闭环已完成，无待办事项</div>`;
  renderOperation(round, view.read_only);
  renderCase(round);
  $("#timeline").innerHTML = view.timeline.slice().reverse().map((entry) => `
    <li><strong>${escapeHTML(entry.title)}</strong><p>${escapeHTML(entry.actor)} · ${escapeHTML(entry.description)}</p>${entry.details ? `<small>${Object.entries(entry.details).map(([key, value]) => `${escapeHTML(key)}: ${escapeHTML(value)}`).join(" · ")}</small>` : ""}<time>${formatTime(entry.occurred_at)} · request_id ${escapeHTML(entry.request_id)}</time></li>`).join("");
  $("#alert").classList.add("hidden");
}

function summaryCells(round) {
  const baseline = round.baseline;
  return [
    ["冻结目标值", baseline ? `${num(baseline.target_value)} ${baseline.unit}` : "待发布"],
    ["允许偏差", baseline ? `± ${num(baseline.tolerance)} ${baseline.unit}` : "待发布"],
    ["初次结果", round.submission ? `${num(round.submission.measured_value)} ${round.submission.unit}` : "待提交"],
    ["提交截止", formatTime(round.submission_deadline)]
  ].map(([name, value]) => `<div class="summary-cell"><span>${name}</span><strong>${escapeHTML(value)}</strong></div>`).join("");
}

function renderOperation(round, readOnly) {
  const target = $("#operation");
  if (readOnly) {
    $("#operation-hint").textContent = "归档摘要已封存";
    target.innerHTML = `<div class="readonly">轮次已关闭，所有业务内容只读。归档摘要指纹：<br><strong>${escapeHTML(round.archive?.digest || "-")}</strong></div>`;
    return;
  }
  const definitions = {
    draft: ["修订草稿与发布预检", draftForm(round) + publishForm(round)],
    published: ["提交盲样结果", resultForm(round)],
    awaiting_confirmation: ["确认偏差与结果更正", confirmForm(round) + correctionForm(round)],
    remediation: round.deviation?.status === "analyzing" ? ["根因分析与措施计划", planForm(round)] : ["措施执行与复测", executionForm(round) + issueResponseForms(round) + planChangeForm(round)],
    awaiting_review: round.deviation?.review_decision === "approved" ? ["关闭轮次", closeForm(round)] : ["技术独立复核", reviewForm(round)]
  };
  const [hint, markup] = definitions[round.status] || ["无可用操作", `<div class="readonly">当前状态没有可执行操作</div>`];
  $("#operation-hint").textContent = hint;
  target.innerHTML = markup;
  target.querySelectorAll("form").forEach((form) => form.addEventListener("submit", submitOperation));
  target.querySelectorAll("[data-preflight]").forEach((button) => button.addEventListener("click", publishPreflight));
  target.querySelectorAll("[data-action-item]").forEach((button) => button.addEventListener("click", completeAction));
  target.querySelectorAll("[data-evidence-correct]").forEach((button) => button.addEventListener("click", correctEvidence));
  target.querySelectorAll("[data-integrity]").forEach((button) => button.addEventListener("click", checkIntegrity));
}

function metaFields(actorLabel = "操作者") {
  return `<label>${actorLabel}<input name="actor" required></label>`;
}
function draftForm(round) {
  return `<form class="operation-form" data-path="draft"><label class="wide">轮次名称<input name="title" value="${escapeHTML(round.title)}" required></label><label>检测项目<input name="analyte" value="${escapeHTML(round.analyte)}" required></label><label>盲样编号<input name="sample_code" value="${escapeHTML(round.sample_code)}" required></label><label>目标值<input name="target_value" type="number" step="any" value="${round.target_value}" required></label><label>允许偏差<input name="tolerance" type="number" step="any" value="${round.tolerance}" required></label><label>单位<input name="unit" value="${escapeHTML(round.unit)}" required></label><label>截止时间<input name="submission_deadline" type="datetime-local" value="${new Date(round.submission_deadline).toISOString().slice(0,16)}" required></label>${metaFields("质量负责人")}<div class="form-actions"><button class="secondary" type="button" data-preflight>发布预检</button><button class="primary">保存草稿修订</button></div></form>`;
}
function correctionForm(round) {
  if (!round.submission) return "";
  return `<form class="operation-form compact" data-path="results/correct"><h4>检测结果更正</h4><label>新检测值<input name="measured_value" type="number" step="any" required></label><label>单位<input name="unit" value="${escapeHTML(round.baseline?.unit || round.submission.unit)}" required></label><label class="wide">方法说明<textarea name="method_note" required>${escapeHTML(round.submission.method_note)}</textarea></label><label class="wide">更正原因<textarea name="correction_reason" required></textarea></label>${metaFields("检测人员")}<div class="form-actions"><button class="secondary">提交更正</button></div></form>`;
}
function issueResponseForms(round) {
  const latest = round.deviation?.retest_rounds?.at(-1);
  if (!latest || latest.decision !== "rejected") return "";
  return latest.issues.filter((issue) => !issue.response).map((issue) => `<form class="operation-form compact" data-path="review/issues/respond"><h4>回应复核问题：${escapeHTML(issue.category)}</h4><p class="wide">${escapeHTML(issue.description)}${issue.requires_action ? "（要求补充措施）" : ""}</p><input type="hidden" name="issue_id" value="${escapeHTML(issue.id)}"><label class="wide">回应说明<textarea name="response" required></textarea></label>${metaFields("执行人员")}<div class="form-actions"><button class="secondary">提交回应</button></div></form>`).join("");
}
function planChangeForm(round) {
  const d = round.deviation;
  const latest = d?.retest_rounds?.at(-1);
  if (!d || (d.retest_rounds?.length && latest?.decision !== "rejected")) return "";
  const inputs = (d.action_items || []).map((item) => `<label class="wide">${item.completed ? "已锁定" : "现有"}措施<input data-plan-item data-id="${escapeHTML(item.id)}" data-required="${item.required}" data-owner="${escapeHTML(item.owner || "")}" value="${escapeHTML(item.description)}" ${latest?.decision === "rejected" || item.completed ? "readonly" : ""}></label>`).join("");
  return `<form class="operation-form compact" data-path="deviation/plan/change"><h4>受控变更措施计划</h4><label>措施负责人<input name="action_owner" value="${escapeHTML(d.action_owner)}" required></label><label>完成期限<input name="action_due_at" type="datetime-local" value="${new Date(d.action_due_at).toISOString().slice(0,16)}" required></label>${inputs}<label class="wide">新增措施（可选）<input name="new_action"></label><label class="wide">变更原因<textarea name="change_reason" required></textarea></label><label class="wide">延期原因（期限延后时必填）<textarea name="extension_reason"></textarea></label>${metaFields("提交人")}<div class="form-actions"><button class="secondary">保存计划变更</button></div></form>`;
}
function publishForm() { return `<form class="operation-form" data-path="publish">${metaFields("质量负责人")}<div class="form-actions"><button class="primary">发布并冻结基线</button></div></form>`; }
function resultForm(round) { return `<form class="operation-form" data-path="results"><label>检测结果<input name="measured_value" type="number" step="any" required></label><label>单位<input name="unit" value="${escapeHTML(round.baseline.unit)}" required></label><label class="wide">方法说明<textarea name="method_note" required></textarea></label>${metaFields("检测人员")}<div class="form-actions"><button class="primary">提交检测结果</button></div></form>`; }
function confirmForm(round) {
  const metrics = round.deviation?.metrics || {};
  const suggested = metrics.suggested_severity || (round.submission.assessment === "deviation" ? "minor" : "none");
  return `<div class="metric-note">绝对偏差 ${num(metrics.absolute_deviation || 0)}；超限量 ${num(metrics.exceedance || 0)}；容差倍数 ${num(metrics.tolerance_ratio || 0)}；系统建议 ${escapeHTML(suggested)}</div><form class="operation-form" data-path="deviation/confirm"><label>确认等级<select name="severity"><option value="minor" ${suggested === "minor" ? "selected" : ""}>一般偏差</option><option value="major" ${suggested === "major" ? "selected" : ""}>重大偏差</option><option value="none" ${suggested === "none" ? "selected" : ""}>有依据的无偏差</option></select></label>${metaFields("质量负责人")}<label class="wide">确认依据（偏离建议时请充分说明）<textarea name="confirmation_note" required></textarea></label><div class="form-actions"><button class="primary">确认结论</button></div></form>`;
}
function planForm() { return `<form class="operation-form" data-path="deviation/plan"><label>人员因素<textarea name="personnel"></textarea></label><label>设备因素<textarea name="equipment"></textarea></label><label>方法因素<textarea name="method"></textarea></label><label>环境因素<textarea name="environment"></textarea></label><label class="wide">根因结论<textarea name="conclusion" required></textarea></label><label>措施负责人<input name="action_owner" required></label><label>完成期限<input name="action_due_at" type="datetime-local" required></label><label class="wide">纠正措施<input name="action_description" required></label>${metaFields("提交人")}<div class="form-actions"><button class="primary">提交分析与计划</button></div></form>`; }
function executionForm(round) {
  const items = round.deviation.action_items || [];
  const actions = items.map((item) => `<div class="action-row ${item.completed ? "done" : ""}"><span>${item.completed ? "✓" : "○"} ${escapeHTML(item.description)}</span>${item.completed ? `<small>${escapeHTML(item.evidence_ref)}</small><button type="button" class="secondary" data-evidence-correct="${escapeHTML(item.id)}">补正证据</button>` : `<button type="button" class="secondary" data-action-item="${escapeHTML(item.id)}">登记证据</button>`}</div>`).join("");
  const ready = items.length && items.filter((item) => item.required).every((item) => item.completed && item.evidence_ref);
  return `<div class="action-list">${actions}</div><div class="form-actions"><button type="button" class="secondary" data-integrity>核验复测完整性</button></div><div id="integrity-result"></div>${ready ? `<form class="operation-form" data-path="retest"><label>复测结果<input name="measured_value" type="number" step="any" required></label><label>单位<input name="unit" value="${escapeHTML(round.baseline.unit)}" required></label><label class="wide">复测方法说明<textarea name="method_note" required></textarea></label>${metaFields("复测人员")}<div class="form-actions"><button class="primary">提交复测并申请复核</button></div></form>` : `<div class="readonly">完成所有必需措施并登记证据后可提交复测。</div>`}`;
}
function reviewForm() { return `<form class="operation-form" data-path="review"><label>复核结论<select name="decision"><option value="approved">通过</option><option value="rejected">退回处置</option></select></label>${metaFields("技术审核员")}<label class="wide">复核意见<textarea name="review_note" required></textarea></label><label>退回问题类别<input name="issue_category" placeholder="例如：方法记录"></label><label>问题说明<input name="issue_description" placeholder="退回时必填"></label><label class="check-filter"><input name="issue_requires_action" type="checkbox"> 要求补充措施</label><div class="form-actions"><button class="primary">提交独立复核</button></div></form>`; }
function closeForm() { return `<form class="operation-form" data-path="close">${metaFields("关闭人")}<div class="form-actions"><button class="danger">关闭并封存归档</button></div></form>`; }

async function submitOperation(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const values = Object.fromEntries(new FormData(form));
  const payload = commandPayload(form.dataset.path, values);
  payload.expected_revision = state.detail.round.revision;
  payload.request_id = requestID(form.dataset.path);
  try {
    const body = await api(`/api/rounds/${encodeURIComponent(state.selected)}/${form.dataset.path}`, { method: "POST", body: JSON.stringify(payload) });
    state.detail = body;
    await refreshAfterMutation(body.round.id, body.idempotent_replay ? "已重放原请求结果" : "操作已记录");
  } catch (error) {
    showAlert(error.code === "revision_conflict" ? "轮次已更新，请刷新后重新确认操作。" : error.message);
    if (error.code === "revision_conflict") await selectRound(state.selected);
  }
}

function commandPayload(path, values) {
  const base = { actor: values.actor };
  if (path === "results" || path === "retest") return { ...base, measured_value: Number(values.measured_value), unit: values.unit, method_note: values.method_note };
  if (path === "results/correct") return { ...base, measured_value: Number(values.measured_value), unit: values.unit, method_note: values.method_note, correction_reason: values.correction_reason };
  if (path === "deviation/confirm") return { ...base, severity: values.severity, confirmation_note: values.confirmation_note };
  if (path === "deviation/plan") return { ...base, root_causes: { personnel: values.personnel, equipment: values.equipment, method: values.method, environment: values.environment, conclusion: values.conclusion }, action_owner: values.action_owner, action_due_at: new Date(values.action_due_at).toISOString(), action_items: [{ description: values.action_description, required: true }] };
  if (path === "deviation/plan/change") {
    const actionItems = [...document.querySelectorAll("[data-plan-item]")].map((input) => ({ id: input.dataset.id, description: input.value, required: input.dataset.required === "true", owner: input.dataset.owner }));
    if (values.new_action?.trim()) actionItems.push({ description: values.new_action.trim(), required: true, owner: values.action_owner });
    return { ...base, root_causes: state.detail.round.deviation.root_causes, action_owner: values.action_owner, action_due_at: new Date(values.action_due_at).toISOString(), action_items: actionItems, change_reason: values.change_reason, extension_reason: values.extension_reason };
  }
  if (path === "review/issues/respond") return { ...base, issue_id: values.issue_id, response: values.response };
  if (path === "review") {
    const issues = values.decision === "rejected" && values.issue_description ? [{ category: values.issue_category, description: values.issue_description, requires_action: values.issue_requires_action === "on" }] : [];
    return { ...base, decision: values.decision, review_note: values.review_note, issues };
  }
  if (path === "draft") return { ...base, title: values.title, analyte: values.analyte, target_value: Number(values.target_value), tolerance: Number(values.tolerance), unit: values.unit, sample_code: values.sample_code, submission_deadline: new Date(values.submission_deadline).toISOString() };
  return base;
}

async function publishPreflight() {
  try {
    const view = await api(`/api/rounds/${encodeURIComponent(state.selected)}/publish/preflight`);
    if (!view.valid) showAlert(Object.values(view.fields).join("；")); else toast(`发布预检通过，当前修订号 ${view.current_revision}`);
  } catch (error) { showAlert(error.message); }
}

async function completeAction(event) {
  const evidence = window.prompt("请输入证据引用（文件编号、记录编号或受控路径）");
  if (!evidence) return;
  const actor = window.prompt("请输入执行人员姓名");
  if (!actor) return;
  const payload = { expected_revision: state.detail.round.revision, request_id: requestID("evidence"), actor, action_item_id: event.currentTarget.dataset.actionItem, evidence_ref: evidence };
  try {
    const body = await api(`/api/rounds/${encodeURIComponent(state.selected)}/actions/complete`, { method: "POST", body: JSON.stringify(payload) });
    state.detail = body;
    await refreshAfterMutation(body.round.id, "措施证据已登记");
  } catch (error) { showAlert(error.message); }
}

async function correctEvidence(event) {
  const evidence = window.prompt("请输入新的证据引用");
  if (!evidence) return;
  const reason = window.prompt("请输入补正原因");
  if (!reason) return;
  const actor = window.prompt("请输入执行人员姓名");
  if (!actor) return;
  const payload = { expected_revision: state.detail.round.revision, request_id: requestID("evidence-correct"), actor, action_item_id: event.currentTarget.dataset.evidenceCorrect, evidence_ref: evidence, reason };
  try { const body = await api(`/api/rounds/${encodeURIComponent(state.selected)}/actions/evidence/correct`, { method: "POST", body: JSON.stringify(payload) }); await refreshAfterMutation(body.round.id, "措施证据已补正"); } catch (error) { showAlert(error.message); }
}

async function checkIntegrity() {
  try {
    const view = await api(`/api/rounds/${encodeURIComponent(state.selected)}/actions/integrity?expected_revision=${state.detail.round.revision}`);
    $("#integrity-result").innerHTML = view.issues.length ? view.issues.map((issue) => `<div class="readonly">${issue.blocking ? "阻断" : "提示"}：${escapeHTML(issue.message)}</div>`).join("") : `<div class="readonly">${view.can_retest ? "必需措施、问题回应和证据均完整，可以提交复测。" : "仍有未回应的复核问题，暂不能再次复测。"}</div>`;
  } catch (error) { showAlert(error.message); }
}

async function createRound(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const values = Object.fromEntries(new FormData(form));
  const payload = { ...values, target_value: Number(values.target_value), tolerance: Number(values.tolerance), submission_deadline: new Date(values.submission_deadline).toISOString(), request_id: requestID("create") };
  try {
    const body = await api("/api/rounds", { method: "POST", body: JSON.stringify(payload) });
    $("#create-dialog").close();
    form.reset();
    await loadRounds(body.round.id);
    toast("轮次草稿已建立");
  } catch (error) { toast(error.message); }
}

async function refreshAfterMutation(id, message) {
  await loadRounds(id);
  toast(message);
}

function renderCase(round) {
  const d = round.deviation;
  if (!d) { $("#case-section").classList.add("hidden"); return; }
  $("#case-section").classList.remove("hidden");
  const items = (d.action_items || []).map((item) => `<div class="action-row ${item.completed ? "done" : ""}"><span>${item.completed ? "已完成" : "待执行"} · ${escapeHTML(item.description)}</span><small>${escapeHTML(item.evidence_ref || "未登记证据")}</small></div>`).join("");
  const versions = (round.result_versions || []).map((result) => `<div class="action-row"><span>结果版本 ${result.version} · ${num(result.measured_value)} ${escapeHTML(result.unit)}</span><small>${escapeHTML(result.correction_reason || "首次提交")} · ${escapeHTML(result.submitted_by)}</small></div>`).join("");
  const retests = (d.retest_rounds || []).map((retest) => `<div class="action-row"><span>复测第 ${retest.number} 轮 · ${num(retest.measured_value)} ${escapeHTML(retest.unit)}</span><small>${escapeHTML(retest.decision || "待复核")} ${escapeHTML(retest.review_note || "")}</small></div>`).join("");
  $("#case-detail").innerHTML = `<div class="case-grid">
    <div class="datum"><span>初步判定</span><strong>${escapeHTML(round.submission?.assessment || "-")}</strong></div>
    <div class="datum"><span>确认等级</span><strong>${escapeHTML(d.severity || "待确认")}</strong></div>
    <div class="datum"><span>量化建议</span><strong>${escapeHTML(d.metrics?.suggested_severity || "-")} · ${num(d.metrics?.tolerance_ratio || 0)} 倍容差</strong></div>
    <div class="datum wide"><span>确认依据</span><p>${escapeHTML(d.confirmation_note || "-")}</p></div>
    <div class="datum"><span>措施负责人</span><strong>${escapeHTML(d.action_owner || "-")}</strong></div>
    <div class="datum"><span>复测结果</span><strong>${d.retest_value == null ? "-" : `${num(d.retest_value)} ${escapeHTML(d.retest_unit)}`}</strong></div>
    ${items ? `<div class="action-list">${items}</div>` : ""}
    ${versions ? `<div class="action-list"><strong>结果版本</strong>${versions}</div>` : ""}
    ${retests ? `<div class="action-list"><strong>复测与复核历史</strong>${retests}</div>` : ""}
  </div>`;
}

function openCreate() {
  const deadline = new Date(Date.now() + 7 * 86400000);
  deadline.setMinutes(deadline.getMinutes() - deadline.getTimezoneOffset());
  $("#create-form [name=submission_deadline]").value = deadline.toISOString().slice(0, 16);
  $("#create-dialog").showModal();
}
function requestID(operation) { return `${operation.replaceAll("/", "-")}-${Date.now()}-${crypto.randomUUID()}`; }
function formatTime(value) { return value ? new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "-"; }
function num(value) { return new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 6 }).format(value); }
function escapeHTML(value) { const span = document.createElement("span"); span.textContent = String(value ?? ""); return span.innerHTML; }
function showAlert(message) { const alert = $("#alert"); alert.textContent = message; alert.className = "alert"; alert.classList.remove("hidden"); }
function toast(message) { const target = $("#toast"); target.textContent = message; target.classList.add("show"); window.setTimeout(() => target.classList.remove("show"), 2600); }
