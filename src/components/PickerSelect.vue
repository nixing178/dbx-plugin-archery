<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { t } from "../i18n";
import { groupedOptionWindow, type PickerOptionGroup } from "../lib/instance-options";
import { moveIndex, optionWindow, orderedOptionWindow } from "../lib/table-picker";
import NavIcon from "./NavIcon.vue";

/**
 * 单值下拉选择器，替代实例 / 库这两个原生 <select>：
 * 原生 select 在宿主 iframe 里首次点击常常只拿到焦点、不弹面板，候选上百上千时一次铺开也会明显卡；
 * 这里点触发器就开（JS 驱动），候选只画前 limit 条，其余靠关键字收窄。
 * 实例下拉传 groups 按数据库类型分组；库下拉继续传扁平 options。
 */
const props = defineProps<{
  modelValue: string;
  /** 扁平候选；传 groups 时可省略。 */
  options?: string[];
  placeholder: string;
  /** 分组候选；传入后忽略 options。 */
  groups?: PickerOptionGroup[];
  loading?: boolean;
  disabled?: boolean;
  /** 允许清空：有值时触发器上出现 ×。 */
  clearable?: boolean;
  /** 候选超过 limit 条时只渲染前 limit 条。 */
  limit?: number;
  /** 候选文案映射：未命中时显示原始值。 */
  optionLabels?: Record<string, string>;
  /** 候选色调映射：命中时给触发器和候选项加 is-<tone> 类。 */
  optionTones?: Record<string, string>;
  /** 候选图标映射：命中时在触发器和候选项前显示 NavIcon。 */
  optionIcons?: Record<string, string>;
  /** 隐藏搜索框：候选很少时用。 */
  hideSearch?: boolean;
  /** 保留候选原始顺序：状态这类有业务顺序的字典用。 */
  keepOrder?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  open: [];
}>();

const keyword = ref("");
const opened = ref(false);
const cursor = ref(-1);
const root = ref<HTMLElement | null>(null);
const trigger = ref<HTMLElement | null>(null);
const search = ref<HTMLInputElement | null>(null);

const window_ = computed(() => {
  if (props.groups) {
    const result = groupedOptionWindow(props.groups, keyword.value, props.limit ?? 200);
    return { groups: result.groups, hidden: result.hidden };
  }
  const result = props.keepOrder
    ? orderedOptionWindow(props.options ?? [], keyword.value, props.limit ?? 200)
    : optionWindow(props.options ?? [], keyword.value, props.limit ?? 200);
  return { groups: [{ label: "", names: result.visible }], hidden: result.hidden };
});
const windowGroups = computed(() => window_.value.groups);
const visible = computed(() => windowGroups.value.flatMap((group) => group.names));
const hidden = computed(() => window_.value.hidden);

function labelOf(value: string): string {
  return props.optionLabels?.[value] ?? value;
}

function toneClass(value: string): string {
  const tone = props.optionTones?.[value];
  return tone ? `is-${tone}` : "";
}

function iconOf(value: string): string {
  return props.optionIcons?.[value] ?? "";
}

function toggle(): void {
  if (props.disabled) return;
  if (opened.value) {
    close();
    return;
  }
  opened.value = true;
  keyword.value = "";
  const picked = visible.value.findIndex((name) => name === props.modelValue);
  cursor.value = picked >= 0 ? picked : visible.value.length > 0 ? 0 : -1;
  emit("open");
  if (props.hideSearch) {
    void nextTick(() => trigger.value?.focus());
  } else {
    void nextTick(() => search.value?.focus());
  }
}

function close(): void {
  opened.value = false;
  keyword.value = "";
  cursor.value = -1;
}

function pick(value: string | undefined): void {
  if (value === undefined) return;
  close();
  emit("update:modelValue", value);
}

function clear(): void {
  close();
  emit("update:modelValue", "");
}

function onInput(): void {
  cursor.value = visible.value.length > 0 ? 0 : -1;
  emit("open");
}

function onKeydown(event: KeyboardEvent): void {
  switch (event.key) {
    case "ArrowDown":
      event.preventDefault();
      cursor.value = moveIndex(cursor.value, 1, visible.value.length);
      break;
    case "ArrowUp":
      event.preventDefault();
      cursor.value = moveIndex(cursor.value, -1, visible.value.length);
      break;
    case "Enter":
      event.preventDefault();
      pick(visible.value[cursor.value] ?? visible.value[0]);
      break;
    case "Escape":
      event.preventDefault();
      close();
      break;
  }
}

function onTriggerKeydown(event: KeyboardEvent): void {
  if (opened.value && props.hideSearch) {
    onKeydown(event);
    return;
  }
  if (event.key === "Enter" || event.key === " ") {
    event.preventDefault();
    toggle();
  }
}

function onDocumentClick(event: MouseEvent): void {
  if (!opened.value) return;
  if (root.value && !root.value.contains(event.target as Node)) close();
}

onMounted(() => document.addEventListener("mousedown", onDocumentClick));
onBeforeUnmount(() => document.removeEventListener("mousedown", onDocumentClick));
</script>

<template>
  <div
    ref="root"
    class="picker"
    :class="{
      'is-open': opened,
      'is-disabled': disabled,
      'has-clear': clearable && modelValue,
      'has-option-tone': !!optionTones,
      'has-option-icon': !!optionIcons,
    }"
  >
    <div
      ref="trigger"
      class="picker-trigger"
      :class="toneClass(modelValue)"
      role="combobox"
      :aria-expanded="opened"
      :aria-disabled="disabled"
      :tabindex="disabled ? -1 : 0"
      :title="labelOf(modelValue) || placeholder"
      @mousedown.prevent="toggle"
      @keydown="onTriggerKeydown"
    >
      <span v-if="modelValue" class="picker-value">
        <NavIcon
          v-if="iconOf(modelValue)"
          :name="iconOf(modelValue)"
          :size="11"
          class="picker-value-icon"
        />
        <span>{{ labelOf(modelValue) }}</span>
      </span>
      <span v-else class="picker-placeholder">{{ placeholder }}</span>
      <span
        v-if="clearable && modelValue && !disabled"
        class="picker-clear"
        :title="t('picker.clear')"
        @mousedown.prevent.stop="clear"
        @click.prevent.stop="clear"
      >
        <NavIcon name="close" :size="10" />
      </span>
      <NavIcon name="chevron" :size="12" class="picker-caret" />
    </div>

    <div v-if="opened" class="picker-pop">
      <label v-if="!hideSearch" class="picker-search">
        <NavIcon name="search" :size="12" />
        <input
          ref="search"
          v-model="keyword"
          class="picker-search-input"
          type="text"
          :placeholder="t('picker.search')"
          :aria-label="t('picker.search')"
          @input="onInput"
          @keydown="onKeydown"
        />
      </label>

      <div v-if="loading" class="picker-note">
        <span class="spinner"></span>
        {{ t("app.loading") }}
      </div>
      <ul v-else-if="visible.length > 0" class="picker-list">
        <template v-for="group in windowGroups" :key="group.label">
          <li v-if="group.label" class="picker-group-head">
            <span class="picker-group-label">{{ group.label }}</span>
            <span class="picker-group-count">{{ group.names.length }}</span>
          </li>
          <li
            v-for="name in group.names"
            :key="name"
            class="picker-item"
            :class="[
              { active: visible.indexOf(name) === cursor, picked: name === modelValue },
              toneClass(name),
            ]"
            @mouseenter="cursor = visible.indexOf(name)"
            @mousedown.prevent="pick(name)"
          >
            <NavIcon
              v-if="iconOf(name)"
              :name="iconOf(name)"
              :size="11"
              class="picker-item-icon"
            />
            <span class="picker-item-name">{{ labelOf(name) }}</span>
            <NavIcon v-if="name === modelValue" name="check" :size="12" class="picker-item-check" />
          </li>
        </template>
      </ul>
      <div v-else class="picker-note">{{ t("picker.empty") }}</div>
      <div v-if="hidden > 0" class="picker-note">{{ t("picker.more", { n: hidden }) }}</div>
    </div>
  </div>
</template>
