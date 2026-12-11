<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { archeryApi, getConnectionId } from "../api";
import { t } from "../i18n";
import { describeError } from "../lib/errors";
import { writeClipboard } from "../lib/clipboard";
import {
  clearOpenState,
  readOpenState,
  readTodoFilterState,
  writeOpenState,
  writeTodoFilterState,
} from "../lib/page-state";
import { buildShareTooltip, buildTodoShareUrl } from "../lib/share";
import {
  buildTodoQuery,
  defaultTodoFilter,
  normalizeTodo,
  todoRowRange,
  todoStatusMeta,
  todoToPrivilegeRow,
  todoToSqlWorkflowRow,
  todoTypeLabelKey,
  todoTypeOptions,
  type TodoFilterState,
} from "../lib/todo";
import type { PrivilegeApplyRow, SqlWorkflowRow, WorkflowTodoRow } from "../types";
import NavIcon from "../components/NavIcon.vue";
import PrivilegeDetailView from "./PrivilegeDetailView.vue";
import SqlWorkflowDetailView from "./SqlWorkflowDetailView.vue";

const props = defineProps<{
  baseUrl: string;
}>();

const emit = defineEmits<{
  toast: [text: string, error?: boolean];
  /** 每次拉到列表后回传总数，顶栏铃铛据此同步（审核完立刻跟着掉）。 */
  total: [count: number];
}>();

/** 与 Archery workflow.html 的 bootstrap-table 一致，每页 20 条。 */
const PAGE_SIZE = 20;

const savedFilter = readTodoFilterState(getConnectionId()) ?? defaultTodoFilter;
const rows = ref<WorkflowTodoRow[]>([]);
const total = ref(0);
const page = ref(savedFilter.page);
/** 0=全部，1=查询权限，2=SQL 上线，3=数据归档（Archery workflow_type）。 */
const workflowType = ref(savedFilter.workflowType);
const keyword = ref(savedFilter.keyword);
const applicant = ref(savedFilter.applicant);
const auditId = ref(savedFilter.auditId);
const createdFrom = ref(savedFilter.createdFrom);
const createdTo = ref(savedFilter.createdTo);
const dense = ref(false);
const loading = ref(false);
const error = ref("");
/** 审核入口解析出的详情目标：为空表示停留在列表。 */
const savedTodoDetail = readOpenState(getConnectionId(), "todoDetail");
const sqlDetail = ref<SqlWorkflowRow | null>(
  savedTodoDetail?.kind === "sql" ? (savedTodoDetail.row as SqlWorkflowRow) : null,
);
const privilegeDetail = ref<PrivilegeApplyRow | null>(
  savedTodoDetail?.kind === "privilege" ? (savedTodoDetail.row as PrivilegeApplyRow) : null,
);
/** 正在解析详情的 auditId，用来禁用对应行的审核按钮。 */
const opening = ref(0);
let debounce: ReturnType<typeof setTimeout> | undefined;

watch([sqlDetail, privilegeDetail], ([sql, privilege]) => {
  if (sql) {
    writeOpenState(getConnectionId(), "todoDetail", { kind: "sql", row: sql });
  } else if (privilege) {
    writeOpenState(getConnectionId(), "todoDetail", { kind: "privilege", row: privilege });
  } else {
    clearOpenState(getConnectionId(), "todoDetail");
  }
});

function currentFilter(): TodoFilterState {
  return {
    workflowType: workflowType.value,
    keyword: keyword.value,
    applicant: applicant.value,
    auditId: auditId.value,
    createdFrom: createdFrom.value,
    createdTo: createdTo.value,
    page: page.value,
  };
}

watch(
  [workflowType, keyword, applicant, auditId, createdFrom, createdTo, page],
  () => writeTodoFilterState(getConnectionId(), currentFilter()),
  { flush: "sync" },
);

const pageCount = computed(() => Math.max(1, Math.ceil(total.value / PAGE_SIZE)));
const range = computed(() => todoRowRange(page.value, PAGE_SIZE, total.value));
const hasFilters = computed(
  () =>
    workflowType.value !== 0 ||
    Boolean(
      keyword.value.trim() ||
        applicant.value.trim() ||
        auditId.value.trim() ||
        createdFrom.value ||
        createdTo.value,
    ),
);

async function load(): Promise<void> {
  loading.value = true;
  error.value = "";
  try {
    const result = await archeryApi.workflowTodos(buildTodoQuery(currentFilter(), PAGE_SIZE));
    rows.value = (result.rows ?? []).map((row) =>
      normalizeTodo(row as unknown as Record<string, unknown>),
    );
    total.value = result.total ?? 0;
    // 筛选后的 total 只描述当前筛选结果，不能改写顶栏铃铛的全量待办数。
    if (!hasFilters.value) emit("total", total.value);
    // 审核完当前页最后一条后总数会缩小，页码越界时退回最后一页再拉一次。
    const lastPage = Math.max(1, Math.ceil(total.value / PAGE_SIZE));
    if (page.value > lastPage) {
      page.value = lastPage;
      await load();
      return;
    }
  } catch (issue) {
    error.value = describeError(issue);
    rows.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

function changeFilter(): void {
  page.value = 1;
  void load();
}

function onSearch(): void {
  if (debounce) clearTimeout(debounce);
  debounce = setTimeout(changeFilter, 300);
}

/** 放大镜按钮：取消未到点的防抖，立即按当前条件回到第一页查询。 */
function applySearch(): void {
  if (debounce) clearTimeout(debounce);
  changeFilter();
}

function resetFilters(): void {
  if (debounce) clearTimeout(debounce);
  workflowType.value = defaultTodoFilter.workflowType;
  keyword.value = defaultTodoFilter.keyword;
  applicant.value = defaultTodoFilter.applicant;
  auditId.value = defaultTodoFilter.auditId;
  createdFrom.value = defaultTodoFilter.createdFrom;
  createdTo.value = defaultTodoFilter.createdTo;
  page.value = defaultTodoFilter.page;
  void load();
}

function go(delta: number): void {
  const next = page.value + delta;
  if (next < 1 || next > pageCount.value) return;
  page.value = next;
  void load();
}

/**
 * 审核：待办行只有 audit_id，先让 sidecar 解析出业务工单号，
 * 再进入插件里已实现的工单详情页完成审核（与 Archery 网页的 302 跳转一致）。
 */
async function openTodo(row: WorkflowTodoRow): Promise<void> {
  if (opening.value) return;
  opening.value = row.auditId;
  try {
    const target = await archeryApi.workflowTodoTarget({ auditId: row.auditId });
    if (target.workflowType === 2) {
      sqlDetail.value = todoToSqlWorkflowRow(row, target.workflowId);
      return;
    }
    if (target.workflowType === 1) {
      privilegeDetail.value = todoToPrivilegeRow(row, target.workflowId);
      return;
    }
    // 数据归档工单插件内没有详情页，避免给一个走不通的入口。
    emit("toast", t("todo.archiveUnsupported"), true);
  } catch (issue) {
    emit("toast", `${t("todo.openFailed")}：${describeError(issue)}`, true);
  } finally {
    opening.value = 0;
  }
}

/** 行内快捷分享：复制待办审批入口直链，由 Archery 302 到对应工单详情。 */
async function shareTodo(row: WorkflowTodoRow): Promise<void> {
  const url = buildTodoShareUrl(props.baseUrl, row.auditId);
  if (!url) {
    emit("toast", t("workflow.shareFailed"), true);
    return;
  }
  const copied = await writeClipboard(url);
  emit("toast", copied ? t("workflow.shareCopied") : t("workflow.shareFailed"), !copied);
}

function titleTooltip(title: string, auditId: number): string {
  return buildShareTooltip(title, buildTodoShareUrl(props.baseUrl, auditId));
}

/** 审核完成或从详情返回：该工单可能已不在待办里，回列表重新拉一次。 */
function onDetailClosed(): void {
  sqlDetail.value = null;
  privilegeDetail.value = null;
  void load();
}

onMounted(load);
</script>

<template>
  <SqlWorkflowDetailView
    v-if="sqlDetail"
    :row="sqlDetail"
    :base-url="baseUrl"
    @back="onDetailClosed"
    @updated="onDetailClosed"
    @toast="(text) => emit('toast', text)"
  />

  <PrivilegeDetailView
    v-else-if="privilegeDetail"
    :row="privilegeDetail"
    :base-url="baseUrl"
    @back="onDetailClosed"
    @audited="onDetailClosed"
    @toast="(text) => emit('toast', text)"
  />

  <div v-else class="page page-fill">
    <h2 class="page-title todo-title">{{ t("todo.title") }}</h2>

    <section class="panel card-fill">
      <div class="panel-heading privilege-toolbar workflow-toolbar todo-filter-row todo-toolbar">
        <select
          v-model.number="workflowType"
          class="form-control form-control-sm workflow-filter todo-type-filter"
          :aria-label="t('todo.colType')"
          @change="changeFilter"
        >
          <option v-for="item in todoTypeOptions" :key="item.value" :value="item.value">
            {{ t(item.labelKey) }}
          </option>
        </select>

        <input
          v-model="applicant"
          class="form-control form-control-sm todo-filter-input"
          type="search"
          :aria-label="t('todo.applicantPlaceholder')"
          :placeholder="t('todo.applicantPlaceholder')"
          @input="onSearch"
        />
        <input
          v-model="auditId"
          class="form-control form-control-sm todo-filter-input"
          type="search"
          inputmode="numeric"
          :aria-label="t('todo.auditIdPlaceholder')"
          :placeholder="t('todo.auditIdPlaceholder')"
          @input="onSearch"
        />
        <input
          v-model="createdFrom"
          class="form-control form-control-sm todo-filter-date"
          type="date"
          :aria-label="t('todo.createdFrom')"
          @change="changeFilter"
        />
        <span class="subtle">~</span>
        <input
          v-model="createdTo"
          class="form-control form-control-sm todo-filter-date"
          type="date"
          :aria-label="t('todo.createdTo')"
          @change="changeFilter"
        />

        <span class="workflow-toolbar-end">
          <input
            v-model="keyword"
            class="form-control form-control-sm privilege-search todo-keyword"
            type="search"
            :placeholder="t('todo.searchPlaceholder')"
            @input="onSearch"
          />
          <button
            class="tool-btn todo-search-btn"
            :title="t('todo.search')"
            @click="applySearch"
          >
            <NavIcon name="search" :size="14" />
          </button>
          <button
            class="tool-btn todo-reset-btn"
            :title="t('todo.resetFilters')"
            @click="resetFilters"
          >
            <NavIcon name="reset" :size="14" />
          </button>
          <button
            class="tool-btn"
            :class="{ 'is-on': dense }"
            :title="t('todo.dense')"
            @click="dense = !dense"
          >
            <NavIcon name="table" :size="14" />
          </button>
        </span>
      </div>

      <div class="panel-body privilege-list-body">
        <div v-if="error" class="error-box">{{ t("todo.loadFailed") }}：{{ error }}</div>
        <div v-else-if="loading" class="empty">
          <span class="spinner"></span>
          <span>{{ t("app.loading") }}</span>
        </div>
        <div v-else-if="rows.length === 0" class="empty">
          {{ t(hasFilters ? "todo.emptyFiltered" : "todo.empty") }}
        </div>

        <template v-else>
          <div class="grid-wrap">
            <table class="data-table todo-table" :class="{ compact: dense }">
              <thead>
                <tr>
                  <th>{{ t("todo.colAuditId") }}</th>
                  <th>{{ t("todo.colTitle") }}</th>
                  <th>{{ t("todo.colGroup") }}</th>
                  <th>{{ t("todo.colType") }}</th>
                  <th>{{ t("todo.colApplicant") }}</th>
                  <th>{{ t("todo.colCreateTime") }}</th>
                  <th>{{ t("todo.colStatus") }}</th>
                  <th>{{ t("todo.colOperation") }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in rows" :key="row.auditId">
                  <td class="todo-id">{{ row.auditId }}</td>
                  <td class="todo-title-cell">
                    <button
                      class="privilege-title-link"
                      :title="titleTooltip(row.title, row.auditId)"
                      @click="openTodo(row)"
                    >
                      {{ row.title || "-" }}
                    </button>
                  </td>
                  <td>{{ row.groupName || "-" }}</td>
                  <td>{{ t(todoTypeLabelKey(row.workflowType)) }}</td>
                  <td>{{ row.applicant || "-" }}</td>
                  <td class="nowrap">{{ row.createTime || "-" }}</td>
                  <td>
                    <span
                      class="privilege-status"
                      :class="`is-${todoStatusMeta(row.status).tone}`"
                    >
                      {{ t(todoStatusMeta(row.status).labelKey) }}
                    </span>
                  </td>
                  <td class="privilege-ops">
                    <button
                      class="btn btn-quiet btn-xs"
                      :disabled="opening === row.auditId"
                      @click="openTodo(row)"
                    >
                      {{ t("todo.audit") }}
                    </button>
                    <button
                      class="btn btn-quiet btn-xs todo-share"
                      :title="t('workflow.share')"
                      @click="shareTodo(row)"
                    >
                      <NavIcon name="link" :size="12" />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="pager">
            <span>{{ t("workflow.records", { from: range.from, to: range.to, total }) }}</span>
            <span class="spacer"></span>
            <span class="subtle">{{ t("result.page", { page, pages: pageCount }) }}</span>
            <button class="btn ghost" :disabled="page <= 1" @click="go(-1)">
              {{ t("result.prev") }}
            </button>
            <button class="btn ghost" :disabled="page >= pageCount" @click="go(1)">
              {{ t("result.next") }}
            </button>
          </div>
        </template>
      </div>
    </section>
  </div>
</template>
