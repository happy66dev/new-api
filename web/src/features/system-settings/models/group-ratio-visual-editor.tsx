/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  AlertTriangle,
  ChevronDown,
  GripVertical,
  Info,
  Plus,
  Trash2,
} from 'lucide-react'
import {
  useState,
  useMemo,
  useEffect,
  useCallback,
  memo,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { Dialog } from '@/components/dialog'
import {
  sideDrawerContentClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
// 多选组件用于在分类行里选择该分类包含的分组喵。
import { MultiSelect } from '@/components/multi-select'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
// Field 与 FieldError 负责在分类名字段下方展示行内校验提示喵。
import { Field, FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'

import { safeJsonParse } from '../utils/json-parser'

type GroupRatioVisualEditorProps = {
  groupRatio: string
  topupGroupRatio: string
  userUsableGroups: string
  modelSquareVisibleGroups: string
  /** 模型广场分组分类映射的 JSON 字符串，键为分组名、值为分类名喵。 */
  modelSquareGroupCategories: string
  groupGroupRatio: string
  autoGroups: string
  maxTokenAutoGroupsField: ReactNode
  groupSpecialUsableGroup: string
  groupRetryTimes: string
  onChange: (field: string, value: string) => void
}

type GroupPricingRow = {
  _id: string
  name: string
  ratio: string
  topupRatio: string
  retryTimes: string
  selectable: boolean
  modelSquareVisible: boolean
  description: string
}

type RegistryEntry = {
  name: string
  ratio: number
}

// GroupCategoryRow 是「模型广场分类」卡片里的一行：一个分类名加它包含的分组列表喵。
type GroupCategoryRow = {
  /** 行内唯一 id，仅用于 React 列表渲染与行定位，不参与保存喵。 */
  _id: string
  /** 分类名，保存前会去掉首尾空白喵。 */
  name: string
  /** 该分类包含的分组名列表，一个分组最多属于一个分类喵。 */
  groups: string[]
}

const sectionCardClassName =
  'relative shadow-sm ring-0 before:pointer-events-none before:absolute before:inset-0 before:rounded-xl before:border before:border-border/90'
const sectionHeaderClassName = 'border-b bg-muted/20'

let groupPricingIdCounter = 0
function createGroupPricingId() {
  groupPricingIdCounter += 1
  return `gpr_${groupPricingIdCounter}`
}

// 分类行自增计数器，保证同一会话内每行 id 唯一喵。
let groupCategoryIdCounter = 0
// createGroupCategoryId 生成分类行唯一 id，新增行与解析已有配置时都会用到喵。
function createGroupCategoryId() {
  // 计数器自增，保证 id 不重复喵。
  groupCategoryIdCounter += 1
  // 返回带前缀的 id，便于在调试面板里区分分组行与分类行喵。
  return `gcat_${groupCategoryIdCounter}`
}

function normalizeRatio(value: unknown): number {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 1
}

function parseRatioMap(value: string): Record<string, number> {
  return safeJsonParse<Record<string, number>>(value, {
    fallback: {},
    silent: true,
  })
}

function parseUsableMap(value: string): Record<string, string> {
  return safeJsonParse<Record<string, string>>(value, {
    fallback: {},
    silent: true,
  })
}

function parseVisibleGroups(value: string): string[] {
  const parsed = safeJsonParse<unknown>(value, { fallback: [], silent: true })
  if (Array.isArray(parsed)) {
    return parsed.filter((item): item is string => typeof item === 'string')
  }
  if (parsed && typeof parsed === 'object') return Object.keys(parsed)
  return []
}

function parseVisibleGroupDescriptions(value: string): Record<string, string> {
  const parsed = safeJsonParse<unknown>(value, { fallback: {}, silent: true })
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
  return Object.fromEntries(
    Object.entries(parsed).filter(
      ([, description]) => typeof description === 'string'
    )
  )
}

// parseGroupCategories 读取「分组名 -> 分类名」映射，并按后端保存时的规则去掉首尾空白、丢弃空项喵。
// 输入：value 为表单里的 JSON 字符串，可能是空串、非法 JSON、数组或正常对象喵。
// 输出：只包含有效分组的分类映射；任何异常输入都退化成空对象，避免编辑器崩溃喵。
function parseGroupCategories(value: string): Record<string, string> {
  // 喵~防御：非法 JSON 时 safeJsonParse 返回空对象兜底，不会抛出异常喵。
  const parsed = safeJsonParse<unknown>(value, { fallback: {}, silent: true })
  // 喵~防御：非对象（null、数组、基本类型）一律视为未配置分类喵。
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
  // 收集清洗后的 [分组名, 分类名] 键值对喵。
  const entries: [string, string][] = []
  // 逐条检查键值类型并去掉首尾空白喵。
  for (const [group, category] of Object.entries(parsed)) {
    // 喵~防御：分类名不是字符串时跳过，避免把数字或对象渲染成文本喵。
    if (typeof category !== 'string') continue
    // 去掉分组名首尾空白，与后端规范化保持一致喵。
    const groupName = group.trim()
    // 去掉分类名首尾空白，纯空格视为未配置喵。
    const categoryName = category.trim()
    // 喵~防御：分组名或分类名为空时跳过该条无效配置喵。
    if (groupName && categoryName) entries.push([groupName, categoryName])
  }
  // 把键值对数组还原成对象返回喵。
  return Object.fromEntries(entries)
}

// groupCategorySignature 生成与键顺序无关的分类签名，用于判断表单值是否真的变化喵。
function groupCategorySignature(categories: Record<string, string>): string {
  // 按键名排序后序列化，避免同一份配置因键顺序不同被判为变化喵。
  return JSON.stringify(
    Object.entries(categories).sort(([a], [b]) => a.localeCompare(b))
  )
}

// buildGroupCategoryRows 把「分组名 -> 分类名」映射转换成按分类聚合的行数据喵。
// 输入：value 为表单里的 JSON 字符串喵。
// 输出：每个分类一行，行内 groups 是该分类包含的分组名列表，行按分类名排序喵。
function buildGroupCategoryRows(value: string): GroupCategoryRow[] {
  // 用分类名做索引，方便把同分类的多个分组聚合到同一行喵。
  const rowsByName = new Map<string, GroupCategoryRow>()
  // 遍历每个有效分组，把分组塞进对应分类行喵。
  for (const [group, category] of Object.entries(parseGroupCategories(value))) {
    // 先看该分类是否已经有行喵。
    const row = rowsByName.get(category)
    // 已有行时只追加分组名，保持行的 id 与名称不变喵。
    if (row) {
      row.groups.push(group)
      continue
    }
    // 首次出现的分类新建一行，并分配新的行 id喵。
    rowsByName.set(category, {
      _id: createGroupCategoryId(),
      name: category,
      groups: [group],
    })
  }
  // 按分类名排序输出，保证每次打开卡片顺序稳定喵。
  return [...rowsByName.values()].sort((a, b) => a.name.localeCompare(b.name))
}

// serializeGroupCategoryRows 把行数据还原成「分组名 -> 分类名」映射喵。
// 键名按后端序列化顺序（字节序）排序，使「改了又改回去」得到与保存前完全一致的字符串喵。
function serializeGroupCategoryRows(
  rows: GroupCategoryRow[]
): Record<string, string> {
  // 收集清洗后的 [分组名, 分类名] 键值对喵。
  const entries: [string, string][] = []
  // 逐行把分类名与它包含的分组展开成键值对喵。
  for (const row of rows) {
    // 去掉分类名首尾空白，空分类不参与保存喵。
    const name = row.name.trim()
    // 喵~防御：分类名为空时跳过整行，避免保存出空标题分类喵。
    if (!name) continue
    // 逐个处理该行里的分组名喵。
    for (const group of row.groups) {
      // 去掉分组名首尾空白喵。
      const groupName = group.trim()
      // 喵~防御：空分组名直接跳过，避免产生空键喵。
      if (groupName) entries.push([groupName, name])
    }
  }
  // 按键名字节序排序，与 Go 端 map 序列化顺序一致，保证结果可复现喵。
  entries.sort(([a], [b]) => {
    // 键相同则顺序不变喵。
    if (a === b) return 0
    // 按字符串大小比较，不依赖本地化规则喵。
    return a < b ? -1 : 1
  })
  // 把键值对还原成对象返回喵。
  return Object.fromEntries(entries)
}

function parseNestedRatioMap(
  value: string
): Record<string, Record<string, number>> {
  return safeJsonParse<Record<string, Record<string, number>>>(value, {
    fallback: {},
    silent: true,
  })
}

function buildGroupPricingRows(
  groupRatio: string,
  userUsableGroups: string,
  modelSquareVisibleGroups: string,
  topupGroupRatio: string,
  groupRetryTimes: string
): GroupPricingRow[] {
  const ratioMap = parseRatioMap(groupRatio)
  const usableMap = parseUsableMap(userUsableGroups)
  const visibleGroups = new Set(parseVisibleGroups(modelSquareVisibleGroups))
  const visibleDescriptions = parseVisibleGroupDescriptions(
    modelSquareVisibleGroups
  )
  const topupMap = parseRatioMap(topupGroupRatio)
  const retryTimesMap = parseRatioMap(groupRetryTimes)
  const names = new Set([
    ...Object.keys(ratioMap),
    ...Object.keys(usableMap),
    ...Object.keys(topupMap),
    ...Object.keys(retryTimesMap),
    ...visibleGroups,
  ])

  return [...names].map((name) => ({
    _id: createGroupPricingId(),
    name,
    ratio: String(normalizeRatio(ratioMap[name])),
    topupRatio: Object.hasOwn(topupMap, name) ? String(topupMap[name]) : '',
    retryTimes: Object.hasOwn(retryTimesMap, name)
      ? String(retryTimesMap[name])
      : '',
    selectable: Object.hasOwn(usableMap, name),
    modelSquareVisible: visibleGroups.has(name),
    description: String(usableMap[name] ?? visibleDescriptions[name] ?? ''),
  }))
}

function serializeGroupPricingRows(rows: GroupPricingRow[]) {
  const groupRatio: Record<string, number> = {}
  const userUsableGroups: Record<string, string> = {}
  const topupGroupRatio: Record<string, number> = {}
  const groupRetryTimes: Record<string, number> = {}
  const modelSquareVisibleGroups: string[] = []

  for (const row of rows) {
    const name = row.name.trim()
    if (!name) continue
    groupRatio[name] = normalizeRatio(row.ratio)
    if (row.selectable) {
      userUsableGroups[name] = row.description
    }
    if (row.modelSquareVisible) {
      modelSquareVisibleGroups.push(name)
    }
    const topup = row.topupRatio.trim()
    if (topup !== '' && Number.isFinite(Number(topup))) {
      topupGroupRatio[name] = Number(topup)
    }
    const retries = row.retryTimes.trim()
    if (retries !== '' && Number.isFinite(Number(retries))) {
      groupRetryTimes[name] = Number(retries)
    }
  }

  const visibleDescriptions = Object.fromEntries(
    rows
      .filter(
        (row) =>
          row.modelSquareVisible &&
          !row.selectable &&
          row.description.trim() !== ''
      )
      .map((row) => [row.name.trim(), row.description])
  )
  return {
    GroupRatio: JSON.stringify(groupRatio, null, 2),
    UserUsableGroups: JSON.stringify(userUsableGroups, null, 2),
    TopupGroupRatio: JSON.stringify(topupGroupRatio, null, 2),
    GroupRetryTimes: JSON.stringify(groupRetryTimes, null, 2),
    ModelSquareVisibleGroups: JSON.stringify(
      Object.keys(visibleDescriptions).length > 0
        ? Object.fromEntries(
            modelSquareVisibleGroups.map((name) => [
              name,
              visibleDescriptions[name] ?? '',
            ])
          )
        : modelSquareVisibleGroups,
      null,
      2
    ),
  }
}

function groupPricingSignature(rows: GroupPricingRow[]): string {
  const serialized = serializeGroupPricingRows(rows)
  return JSON.stringify({
    groupRatio: parseRatioMap(serialized.GroupRatio),
    userUsableGroups: parseUsableMap(serialized.UserUsableGroups),
    topupGroupRatio: parseRatioMap(serialized.TopupGroupRatio),
    groupRetryTimes: parseRatioMap(serialized.GroupRetryTimes),
    modelSquareVisibleGroups: parseVisibleGroups(
      serialized.ModelSquareVisibleGroups
    ),
    modelSquareGroupDescriptions: parseVisibleGroupDescriptions(
      serialized.ModelSquareVisibleGroups
    ),
  })
}

function sourceGroupPricingSignature(
  groupRatio: string,
  userUsableGroups: string,
  topupGroupRatio: string,
  groupRetryTimes: string,
  modelSquareVisibleGroups: string
): string {
  return JSON.stringify({
    groupRatio: parseRatioMap(groupRatio),
    userUsableGroups: parseUsableMap(userUsableGroups),
    topupGroupRatio: parseRatioMap(topupGroupRatio),
    groupRetryTimes: parseRatioMap(groupRetryTimes),
    modelSquareVisibleGroups: parseVisibleGroups(modelSquareVisibleGroups),
    modelSquareGroupDescriptions: parseVisibleGroupDescriptions(
      modelSquareVisibleGroups
    ),
  })
}

function UnknownGroupBadge() {
  const { t } = useTranslation()
  return (
    <StatusBadge variant='danger' copyable={false}>
      <AlertTriangle className='mr-1 h-3 w-3' />
      {t('Not in pricing table')}
    </StatusBadge>
  )
}

type GroupNameSelectProps = {
  options: string[]
  value: string | null
  placeholder: string
  onValueChange: (value: string) => void
  className?: string
}

function GroupNameSelect(props: GroupNameSelectProps) {
  const options = useMemo(() => {
    if (props.value && !props.options.includes(props.value)) {
      return [props.value, ...props.options]
    }
    return props.options
  }, [props.options, props.value])

  return (
    <Combobox
      options={options.map((name) => ({ value: name, label: name }))}
      value={props.value}
      onValueChange={(value) => {
        if (value) props.onValueChange(value)
      }}
      className={props.className ?? 'w-48'}
      placeholder={props.placeholder}
      aria-label={props.placeholder}
    />
  )
}

export const GroupRatioVisualEditor = memo(function GroupRatioVisualEditor({
  groupRatio,
  topupGroupRatio,
  userUsableGroups,
  modelSquareVisibleGroups,
  // 模型广场分组分类的当前表单值喵。
  modelSquareGroupCategories,
  groupGroupRatio,
  autoGroups,
  maxTokenAutoGroupsField,
  groupSpecialUsableGroup,
  groupRetryTimes,
  onChange,
}: GroupRatioVisualEditorProps) {
  const { t } = useTranslation()
  const [detailGroup, setDetailGroup] = useState<string | null>(null)

  const registry = useMemo<RegistryEntry[]>(() => {
    const ratioMap = parseRatioMap(groupRatio)
    const usableMap = parseUsableMap(userUsableGroups)
    const topupMap = parseRatioMap(topupGroupRatio)
    const retryTimesMap = parseRatioMap(groupRetryTimes)
    const names = new Set([
      ...Object.keys(ratioMap),
      ...Object.keys(usableMap),
      ...Object.keys(topupMap),
      ...Object.keys(retryTimesMap),
    ])
    return [...names].map((name) => ({
      name,
      ratio: normalizeRatio(ratioMap[name]),
    }))
  }, [groupRatio, userUsableGroups, topupGroupRatio, groupRetryTimes])

  const registryNames = useMemo(
    () => registry.map((entry) => entry.name),
    [registry]
  )

  // Auto groups
  const autoGroupsList = useMemo(() => {
    return safeJsonParse<string[]>(autoGroups, {
      fallback: [],
      context: 'auto groups',
    })
  }, [autoGroups])

  const handleAutoGroupAdd = useCallback(
    (name: string) => {
      if (autoGroupsList.includes(name)) return
      onChange('AutoGroups', JSON.stringify([...autoGroupsList, name], null, 2))
    },
    [autoGroupsList, onChange]
  )

  const handleAutoGroupDelete = useCallback(
    (index: number) => {
      const list = autoGroupsList.filter((_, i) => i !== index)
      onChange('AutoGroups', JSON.stringify(list, null, 2))
    },
    [autoGroupsList, onChange]
  )

  const handleAutoGroupMove = useCallback(
    (index: number, direction: 'up' | 'down') => {
      const list = [...autoGroupsList]
      const newIndex = direction === 'up' ? index - 1 : index + 1
      if (newIndex < 0 || newIndex >= list.length) return
      ;[list[index], list[newIndex]] = [list[newIndex], list[index]]
      onChange('AutoGroups', JSON.stringify(list, null, 2))
    },
    [autoGroupsList, onChange]
  )

  const autoGroupCandidates = useMemo(
    () => registryNames.filter((name) => !autoGroupsList.includes(name)),
    [registryNames, autoGroupsList]
  )

  return (
    <div className='space-y-4'>
      <GroupPricingTable
        groupRatio={groupRatio}
        userUsableGroups={userUsableGroups}
        modelSquareVisibleGroups={modelSquareVisibleGroups}
        topupGroupRatio={topupGroupRatio}
        groupRetryTimes={groupRetryTimes}
        onChange={onChange}
        onShowDetail={setDetailGroup}
      />

      {/* 模型广场分类卡片：每行一个分类名并选择它包含的分组喵。 */}
      <GroupCategoryCard
        groups={registryNames}
        value={modelSquareGroupCategories}
        onChange={onChange}
      />

      <GroupOverrideRules
        registry={registry}
        groupGroupRatio={groupGroupRatio}
        onChange={onChange}
      />

      {/* Auto Groups */}
      <Card className={sectionCardClassName}>
        <CardHeader className={sectionHeaderClassName}>
          <CardTitle>{t('Auto assignment order')}</CardTitle>
          <CardDescription>
            {t(
              'Priority order for tokens in the auto group. The system tries groups from top to bottom.'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className='space-y-4'>
            {maxTokenAutoGroupsField}
            <GroupNameSelect
              options={autoGroupCandidates}
              value={null}
              placeholder={t('Add group')}
              onValueChange={handleAutoGroupAdd}
            />
            {autoGroupsList.length > 0 && (
              <div className='space-y-2'>
                {autoGroupsList.map((group, index) => (
                  <div
                    key={group}
                    className='flex items-center gap-2 rounded-md border p-3'
                  >
                    <GripVertical className='text-muted-foreground h-4 w-4' />
                    <span className='font-medium'>{group}</span>
                    {!registryNames.includes(group) && <UnknownGroupBadge />}
                    <div className='ml-auto flex gap-1'>
                      <Button
                        variant='ghost'
                        size='sm'
                        disabled={index === 0}
                        onClick={() => handleAutoGroupMove(index, 'up')}
                      >
                        ↑
                      </Button>
                      <Button
                        variant='ghost'
                        size='sm'
                        disabled={index === autoGroupsList.length - 1}
                        onClick={() => handleAutoGroupMove(index, 'down')}
                      >
                        ↓
                      </Button>
                      <Button
                        variant='ghost'
                        size='sm'
                        onClick={() => handleAutoGroupDelete(index)}
                      >
                        <Trash2 className='h-4 w-4' />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </CardContent>
      </Card>

      <GroupDetailSheet
        groupName={detailGroup}
        onOpenChange={(open) => {
          if (!open) setDetailGroup(null)
        }}
        registry={registry}
        topupGroupRatio={topupGroupRatio}
        userUsableGroups={userUsableGroups}
        groupGroupRatio={groupGroupRatio}
        // 把分类映射传给详情抽屉，用于展示该分组所属分类喵。
        modelSquareGroupCategories={modelSquareGroupCategories}
        autoGroups={autoGroupsList}
        groupSpecialUsableGroup={groupSpecialUsableGroup}
      />
    </div>
  )
})

type GroupPricingTableProps = {
  groupRatio: string
  userUsableGroups: string
  modelSquareVisibleGroups: string
  topupGroupRatio: string
  groupRetryTimes: string
  onChange: (field: string, value: string) => void
  onShowDetail: (name: string) => void
}

function GroupPricingTable({
  groupRatio,
  userUsableGroups,
  topupGroupRatio,
  groupRetryTimes,
  modelSquareVisibleGroups,
  onChange,
  onShowDetail,
}: GroupPricingTableProps) {
  const { t } = useTranslation()
  const [rows, setRows] = useState<GroupPricingRow[]>(() =>
    buildGroupPricingRows(
      groupRatio,
      userUsableGroups,
      modelSquareVisibleGroups,
      topupGroupRatio,
      groupRetryTimes
    )
  )

  useEffect(() => {
    const incomingSignature = sourceGroupPricingSignature(
      groupRatio,
      userUsableGroups,
      topupGroupRatio,
      groupRetryTimes,
      modelSquareVisibleGroups
    )
    setRows((currentRows) => {
      if (groupPricingSignature(currentRows) === incomingSignature) {
        return currentRows
      }
      return buildGroupPricingRows(
        groupRatio,
        userUsableGroups,
        modelSquareVisibleGroups,
        topupGroupRatio,
        groupRetryTimes
      )
    })
  }, [
    groupRatio,
    userUsableGroups,
    modelSquareVisibleGroups,
    topupGroupRatio,
    groupRetryTimes,
  ])

  const emitRows = useCallback(
    (nextRows: GroupPricingRow[]) => {
      setRows(nextRows)
      const serialized = serializeGroupPricingRows(nextRows)
      onChange('GroupRatio', serialized.GroupRatio)
      onChange('UserUsableGroups', serialized.UserUsableGroups)
      onChange('TopupGroupRatio', serialized.TopupGroupRatio)
      onChange('GroupRetryTimes', serialized.GroupRetryTimes)
      onChange('ModelSquareVisibleGroups', serialized.ModelSquareVisibleGroups)
    },
    [onChange]
  )

  const updateRow = useCallback(
    (
      id: string,
      field: Exclude<keyof GroupPricingRow, '_id'>,
      value: string | number | boolean
    ) => {
      emitRows(
        rows.map((row) => (row._id === id ? { ...row, [field]: value } : row))
      )
    },
    [emitRows, rows]
  )

  const addRow = useCallback(() => {
    const existingNames = new Set(rows.map((row) => row.name))
    let index = 1
    let name = `group_${index}`
    while (existingNames.has(name)) {
      index += 1
      name = `group_${index}`
    }
    emitRows([
      ...rows,
      {
        _id: createGroupPricingId(),
        name,
        ratio: '1',
        topupRatio: '',
        retryTimes: '',
        selectable: true,
        modelSquareVisible: false,
        description: '',
      },
    ])
  }, [emitRows, rows])

  const removeRow = useCallback(
    (id: string) => {
      emitRows(rows.filter((row) => row._id !== id))
    },
    [emitRows, rows]
  )

  const duplicateNames = useMemo(() => {
    const counts = new Map<string, number>()
    for (const row of rows) {
      const name = row.name.trim()
      if (!name) continue
      counts.set(name, (counts.get(name) ?? 0) + 1)
    }
    return [...counts.entries()]
      .filter(([, count]) => count > 1)
      .map(([name]) => name)
  }, [rows])

  return (
    <Card className={sectionCardClassName}>
      <CardHeader className={sectionHeaderClassName}>
        <div className='flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between'>
          <div>
            <CardTitle>{t('Pricing groups')}</CardTitle>
            <CardDescription>
              {t(
                'All group names live here. Ratio applies when calls are billed as this group; top-up ratio applies to users whose account is in this group.'
              )}
            </CardDescription>
          </div>
          <Button onClick={addRow} size='sm' className='sm:self-start'>
            <Plus className='mr-2 h-4 w-4' />
            {t('Add group')}
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        <div className='space-y-3'>
          <StaticDataTable
            data={rows}
            getRowKey={(row) => row._id}
            emptyClassName='text-muted-foreground h-20 text-sm'
            emptyContent={t('No groups yet. Add a group to get started.')}
            columns={[
              {
                id: 'group',
                header: t('Group name'),
                className: 'min-w-40',
                cell: (row) => (
                  <Input
                    value={row.name}
                    onChange={(event) =>
                      updateRow(row._id, 'name', event.target.value)
                    }
                    aria-invalid={duplicateNames.includes(row.name.trim())}
                  />
                ),
              },
              {
                id: 'ratio',
                header: t('Ratio'),
                className: 'w-32 min-w-32',
                cell: (row) => (
                  <Input
                    type='number'
                    min={0}
                    step={0.1}
                    value={row.ratio}
                    onChange={(event) =>
                      updateRow(row._id, 'ratio', event.target.value)
                    }
                  />
                ),
              },
              {
                id: 'topup-ratio',
                header: t('Top-up ratio'),
                className: 'w-32 min-w-32',
                cell: (row) => (
                  <Input
                    type='number'
                    min={0}
                    step={0.1}
                    value={row.topupRatio}
                    placeholder={t('Not set')}
                    onChange={(event) =>
                      updateRow(row._id, 'topupRatio', event.target.value)
                    }
                  />
                ),
              },
              {
                id: 'retry-times',
                header: t('Retry Times'),
                className: 'w-32',
                cell: (row) => (
                  <Input
                    type='number'
                    min={0}
                    max={10}
                    step={1}
                    value={row.retryTimes}
                    placeholder={t('Inherit global')}
                    onChange={(event) =>
                      updateRow(row._id, 'retryTimes', event.target.value)
                    }
                  />
                ),
              },
              {
                id: 'selectable',
                header: t('User selectable'),
                className: 'w-28 text-center',
                cell: (row) => (
                  <div className='flex justify-center'>
                    <Checkbox
                      checked={row.selectable}
                      onCheckedChange={(checked) =>
                        updateRow(row._id, 'selectable', checked === true)
                      }
                      aria-label={t('User selectable')}
                    />
                  </div>
                ),
              },
              {
                id: 'model-square-visible',
                header: t('Model plaza visible'),
                className: 'w-32 text-center',
                cell: (row) => (
                  <div className='flex justify-center'>
                    <Checkbox
                      checked={row.modelSquareVisible}
                      onCheckedChange={(checked) =>
                        updateRow(
                          row._id,
                          'modelSquareVisible',
                          checked === true
                        )
                      }
                      aria-label={t('Model plaza visible')}
                    />
                  </div>
                ),
              },
              {
                id: 'description',
                header: t('Description'),
                className: 'min-w-56',
                cell: (row) => (
                  <Textarea
                    rows={2}
                    className='min-h-16 resize-y'
                    value={row.description}
                    placeholder={t('Group description')}
                    onChange={(event) =>
                      updateRow(row._id, 'description', event.target.value)
                    }
                  />
                ),
              },
              {
                id: 'actions',
                header: t('Actions'),
                className: 'text-right',
                cellClassName: 'text-right',
                cell: (row) => (
                  <div className='flex justify-end gap-1'>
                    <Button
                      variant='ghost'
                      size='sm'
                      onClick={() => onShowDetail(row.name.trim())}
                      disabled={!row.name.trim()}
                      aria-label={t('Details')}
                    >
                      <Info className='h-4 w-4' />
                    </Button>
                    <Button
                      variant='ghost'
                      size='sm'
                      onClick={() => removeRow(row._id)}
                      aria-label={t('Delete')}
                    >
                      <Trash2 className='h-4 w-4' />
                    </Button>
                  </div>
                ),
              },
            ]}
          />

          {duplicateNames.length > 0 && (
            <p className='text-destructive text-sm'>
              {t('Duplicate group names: {{names}}', {
                names: duplicateNames.join(', '),
              })}
            </p>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

// 分类名最大长度，与后端 maxModelSquareGroupCategoryRunes 保持一致喵。
const MAX_GROUP_CATEGORY_NAME_LENGTH = 32

type GroupCategoryCardProps = {
  /** 定价表里当前存在的分组名，用于提示配置了不存在分组的分类喵。 */
  groups: string[]
  /** 分组分类映射的 JSON 字符串喵。 */
  value: string
  /** 表单字段变更回调，写入 ModelSquareGroupCategories 字段喵。 */
  onChange: (field: string, value: string) => void
}

// GroupCategoryCard 是「模型广场分类」维护卡片喵。
// 每行代表一个分类：填写分类名，并多选该分类包含的分组；一个分组最多属于一个分类喵。
// 输入：value 为分组分类映射 JSON；groups 为当前定价表里的分组名列表喵。
// 输出：通过 onChange 回写序列化后的映射字符串；分类名为空或重复时在字段下方给出提示喵。
function GroupCategoryCard(props: GroupCategoryCardProps) {
  const { t } = useTranslation()
  // 本地行状态，允许存在「尚未填写分类名」或「尚未选分组」的临时行喵。
  const [rows, setRows] = useState<GroupCategoryRow[]>(() =>
    buildGroupCategoryRows(props.value)
  )

  useEffect(() => {
    // 先把外部传入的值转成签名，用于与本地行序列化结果比较喵。
    const incomingSignature = groupCategorySignature(
      parseGroupCategories(props.value)
    )
    setRows((currentRows) => {
      // 本地行序列化后的签名，代表当前会被保存的内容喵。
      const currentSignature = groupCategorySignature(
        serializeGroupCategoryRows(currentRows)
      )
      // 签名一致说明只是键顺序或临时空行差异，保留本地行以免打断输入喵。
      if (currentSignature === incomingSignature) return currentRows
      // 签名不一致（例如切到 JSON 模式编辑后切回、或重置表单）时按新值重建行喵。
      return buildGroupCategoryRows(props.value)
    })
  }, [props.value])

  // emitRows 更新本地行并把序列化结果写回表单字段喵。
  const emitRows = (nextRows: GroupCategoryRow[]) => {
    setRows(nextRows)
    props.onChange(
      'ModelSquareGroupCategories',
      JSON.stringify(serializeGroupCategoryRows(nextRows), null, 2)
    )
  }

  // updateRow 按行 id 局部更新字段，避免整表重建导致输入框失焦喵。
  const updateRow = (
    id: string,
    patch: Partial<Omit<GroupCategoryRow, '_id'>>
  ) => {
    emitRows(rows.map((row) => (row._id === id ? { ...row, ...patch } : row)))
  }

  // 新增的分类还没有选分组，因此不会改变已保存的映射，只影响本地行展示喵。
  const addRow = () => {
    setRows([...rows, { _id: createGroupCategoryId(), name: '', groups: [] }])
  }

  // 定价表里的分组名集合，用于判断某个分组是否已经不存在喵。
  const knownGroups = new Set(props.groups)
  // 记录每个分组当前属于哪一行分类，用于把已被别的分类占用的分组从下拉里隐藏喵。
  const categoryIdByGroup = new Map<string, string>()
  // 统计分类名出现次数，用于提示重名喵。
  const nameCounts = new Map<string, number>()
  // 逐行收集分组归属与分类名计数喵。
  for (const row of rows) {
    for (const group of row.groups) categoryIdByGroup.set(group, row._id)
    // 去掉首尾空白后再计数，避免「A」与「 A 」被当成两个不同分类喵。
    const name = row.name.trim()
    if (name) nameCounts.set(name, (nameCounts.get(name) ?? 0) + 1)
  }
  // 出现次数大于 1 的分类名集合，用于逐行提示重名喵。
  const duplicateNames = new Set(
    [...nameCounts.entries()]
      .filter(([, count]) => count > 1)
      .map(([name]) => name)
  )

  return (
    <Card className={sectionCardClassName}>
      <CardHeader className={sectionHeaderClassName}>
        <div className='flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between'>
          <div>
            <CardTitle>{t('Model plaza categories')}</CardTitle>
            <CardDescription>
              {t(
                'The model plaza group filter lists uncategorized groups first, then each category under its own heading. A group belongs to at most one category; categories without groups are not saved.'
              )}
            </CardDescription>
          </div>
          <Button onClick={addRow} size='sm' className='sm:self-start'>
            <Plus className='mr-2 h-4 w-4' />
            {t('Add category')}
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        <StaticDataTable
          data={rows}
          getRowKey={(row) => row._id}
          emptyClassName='text-muted-foreground h-20 text-sm'
          emptyContent={t(
            'No categories yet. All groups appear uncategorized in the model plaza.'
          )}
          columns={[
            {
              id: 'name',
              header: t('Category name'),
              className: 'w-56 min-w-44',
              cellClassName: 'align-top whitespace-normal',
              cell: (row) => {
                // 去掉首尾空白后的分类名，用于校验喵。
                const name = row.name.trim()
                // 当前行需要展示的字段级错误文案，没有错误时为 null喵。
                let error: string | null = null
                // 已选分组但没填分类名时提示必填喵。
                if (!name && row.groups.length > 0) {
                  error = t('Category name is required')
                } else if (name && duplicateNames.has(name)) {
                  // 分类名重复时提示具体重名名称；空名已在上面按必填处理，不再重复提示喵。
                  error = t('Duplicate category names: {{names}}', {
                    names: name,
                  })
                }
                // 错误提示元素的 id，供输入框 aria-describedby 关联喵。
                const errorId = `${row._id}-name-error`
                return (
                  <Field data-invalid={error !== null} className='gap-1.5'>
                    <Input
                      aria-label={t('Category name')}
                      value={row.name}
                      maxLength={MAX_GROUP_CATEGORY_NAME_LENGTH}
                      placeholder={t('Category name')}
                      aria-invalid={error !== null}
                      aria-describedby={error ? errorId : undefined}
                      onChange={(event) =>
                        updateRow(row._id, { name: event.target.value })
                      }
                    />
                    {error && (
                      <FieldError id={errorId} className='text-xs'>
                        {error}
                      </FieldError>
                    )}
                  </Field>
                )
              },
            },
            {
              id: 'groups',
              header: t('Groups'),
              className: 'min-w-72',
              cellClassName: 'align-top whitespace-normal',
              cell: (row) => {
                // 已配置但定价表里已经不存在的分组，需要单独提示管理员喵。
                const missingGroups = row.groups.filter(
                  (group) => !knownGroups.has(group)
                )
                // 可选项：本行可用的已知分组 + 已失效分组（带警告图标）喵。
                const options = [
                  ...props.groups
                    .filter(
                      (group) =>
                        (categoryIdByGroup.get(group) ?? row._id) === row._id
                    )
                    .map((group) => ({ value: group, label: group })),
                  ...missingGroups.map((group) => ({
                    value: group,
                    label: group,
                    icon: <AlertTriangle className='text-destructive size-3' />,
                  })),
                ]
                return (
                  <div className='space-y-1.5'>
                    <MultiSelect
                      options={options}
                      selected={row.groups}
                      onChange={(groups) => updateRow(row._id, { groups })}
                      placeholder={t('Select groups')}
                      emptyText={t('No groups available')}
                    />
                    {missingGroups.length > 0 && (
                      <p className='text-destructive text-xs'>
                        {t('Not in pricing table: {{names}}', {
                          names: missingGroups.join(', '),
                        })}
                      </p>
                    )}
                  </div>
                )
              },
            },
            {
              id: 'actions',
              header: t('Actions'),
              className: 'text-right',
              cellClassName: 'text-right align-top',
              cell: (row) => (
                <Button
                  variant='ghost'
                  size='sm'
                  onClick={() =>
                    emitRows(rows.filter((item) => item._id !== row._id))
                  }
                  aria-label={t('Delete')}
                >
                  <Trash2 className='h-4 w-4' />
                </Button>
              ),
            },
          ]}
        />
      </CardContent>
    </Card>
  )
}

type GroupOverride = {
  targetGroup: string
  ratio: number
}

type GroupOverrideRulesProps = {
  registry: RegistryEntry[]
  groupGroupRatio: string
  onChange: (field: string, value: string) => void
}

function GroupOverrideRules({
  registry,
  groupGroupRatio,
  onChange,
}: GroupOverrideRulesProps) {
  const { t } = useTranslation()
  const [userGroupDialogOpen, setUserGroupDialogOpen] = useState(false)
  const [userGroupInput, setUserGroupInput] = useState<string | null>(null)
  const [overrideDialogOpen, setOverrideDialogOpen] = useState(false)
  const [overrideUserGroup, setOverrideUserGroup] = useState<string | null>(
    null
  )
  const [overrideEditData, setOverrideEditData] =
    useState<GroupOverride | null>(null)

  const registryNames = useMemo(
    () => registry.map((entry) => entry.name),
    [registry]
  )

  const baseRatioByName = useMemo(() => {
    const map = new Map<string, number>()
    for (const entry of registry) map.set(entry.name, entry.ratio)
    return map
  }, [registry])

  const groupGroupRatioList = useMemo(() => {
    const map = parseNestedRatioMap(groupGroupRatio)
    return Object.entries(map).map(([userGroup, overrides]) => ({
      userGroup,
      overrides: Object.entries(overrides).map(([targetGroup, ratio]) => ({
        targetGroup,
        ratio,
      })),
    }))
  }, [groupGroupRatio])

  const emitMap = useCallback(
    (map: Record<string, Record<string, number>>) => {
      onChange('GroupGroupRatio', JSON.stringify(map, null, 2))
    },
    [onChange]
  )

  const handleUserGroupSave = useCallback(() => {
    if (!userGroupInput) return
    const map = parseNestedRatioMap(groupGroupRatio)
    if (!map[userGroupInput]) {
      map[userGroupInput] = {}
    }
    emitMap(map)
    setUserGroupDialogOpen(false)
    setUserGroupInput(null)
  }, [userGroupInput, groupGroupRatio, emitMap])

  const handleUserGroupDelete = useCallback(
    (userGroup: string) => {
      const map = parseNestedRatioMap(groupGroupRatio)
      delete map[userGroup]
      emitMap(map)
    },
    [groupGroupRatio, emitMap]
  )

  const handleOverrideAdd = useCallback((userGroup: string) => {
    setOverrideUserGroup(userGroup)
    setOverrideEditData(null)
    setOverrideDialogOpen(true)
  }, [])

  const handleOverrideEdit = useCallback(
    (userGroup: string, override: GroupOverride) => {
      setOverrideUserGroup(userGroup)
      setOverrideEditData(override)
      setOverrideDialogOpen(true)
    },
    []
  )

  const handleOverrideSave = useCallback(
    (targetGroup: string, ratio: number, oldTargetGroup?: string) => {
      if (!overrideUserGroup) return
      const map = parseNestedRatioMap(groupGroupRatio)
      if (!map[overrideUserGroup]) {
        map[overrideUserGroup] = {}
      }
      if (oldTargetGroup && oldTargetGroup !== targetGroup) {
        delete map[overrideUserGroup][oldTargetGroup]
      }
      map[overrideUserGroup][targetGroup] = ratio
      emitMap(map)
      setOverrideDialogOpen(false)
    },
    [overrideUserGroup, groupGroupRatio, emitMap]
  )

  const handleOverrideDelete = useCallback(
    (userGroup: string, targetGroup: string) => {
      const map = parseNestedRatioMap(groupGroupRatio)
      if (map[userGroup]) {
        delete map[userGroup][targetGroup]
        if (Object.keys(map[userGroup]).length === 0) {
          delete map[userGroup]
        }
      }
      emitMap(map)
    },
    [groupGroupRatio, emitMap]
  )

  return (
    <Card className={sectionCardClassName}>
      <CardHeader className={sectionHeaderClassName}>
        <CardTitle>{t('Special ratio rules')}</CardTitle>
        <CardDescription>
          {t(
            'Each rule reads as a sentence: users of one group pay a special ratio when billed as another group. Without a rule, the billing group base ratio applies.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className='space-y-4'>
          <Button
            onClick={() => {
              setUserGroupInput(null)
              setUserGroupDialogOpen(true)
            }}
            size='sm'
          >
            <Plus className='mr-2 h-4 w-4' />
            {t('Add user group')}
          </Button>
          {groupGroupRatioList.length > 0 && (
            <div className='space-y-3'>
              {groupGroupRatioList.map((userGroupData) => (
                <Collapsible key={userGroupData.userGroup}>
                  <div className='rounded-lg border'>
                    <div className='flex items-center justify-between p-4'>
                      <div className='flex items-center gap-2'>
                        <CollapsibleTrigger
                          render={<Button variant='ghost' size='sm' />}
                        >
                          <ChevronDown className='h-4 w-4' />
                        </CollapsibleTrigger>
                        <span className='font-semibold'>
                          {userGroupData.userGroup}
                        </span>
                        {!registryNames.includes(userGroupData.userGroup) && (
                          <AlertTriangle
                            className='text-destructive h-4 w-4'
                            aria-label={t('Not in pricing table')}
                          />
                        )}
                        <span className='text-muted-foreground text-sm'>
                          {t('{{count}} override', {
                            count: userGroupData.overrides.length,
                          })}
                        </span>
                      </div>
                      <div className='flex gap-2'>
                        <Button
                          variant='ghost'
                          size='sm'
                          onClick={() =>
                            handleOverrideAdd(userGroupData.userGroup)
                          }
                        >
                          <Plus className='h-4 w-4' />
                        </Button>
                        <Button
                          variant='ghost'
                          size='sm'
                          onClick={() =>
                            handleUserGroupDelete(userGroupData.userGroup)
                          }
                        >
                          <Trash2 className='h-4 w-4' />
                        </Button>
                      </div>
                    </div>
                    <CollapsibleContent>
                      {userGroupData.overrides.length > 0 && (
                        <div className='border-t'>
                          <StaticDataTable
                            className='rounded-none border-0'
                            data={userGroupData.overrides}
                            getRowKey={(override) => override.targetGroup}
                            columns={[
                              {
                                id: 'target-group',
                                header: t('Billing group'),
                                cellClassName: 'font-medium',
                                cell: (override) => (
                                  <span className='inline-flex items-center gap-1.5'>
                                    {override.targetGroup}
                                    {!registryNames.includes(
                                      override.targetGroup
                                    ) && (
                                      <AlertTriangle
                                        className='text-destructive h-3.5 w-3.5'
                                        aria-label={t('Not in pricing table')}
                                      />
                                    )}
                                  </span>
                                ),
                              },
                              {
                                id: 'ratio',
                                header: t('Ratio'),
                                cell: (override) => {
                                  const baseRatio = baseRatioByName.get(
                                    override.targetGroup
                                  )
                                  return (
                                    <span className='inline-flex items-center gap-1.5'>
                                      {override.ratio}
                                      {baseRatio !== undefined &&
                                        baseRatio !== override.ratio && (
                                          <span className='text-muted-foreground text-xs'>
                                            {t('(instead of {{ratio}})', {
                                              ratio: baseRatio,
                                            })}
                                          </span>
                                        )}
                                    </span>
                                  )
                                },
                              },
                              {
                                id: 'actions',
                                header: t('Actions'),
                                className: 'text-right',
                                cellClassName: 'text-right',
                                cell: (override) => (
                                  <StaticRowActions
                                    editLabel={t('Edit')}
                                    deleteLabel={t('Delete')}
                                    menuLabel={t('Open menu')}
                                    onEdit={() =>
                                      handleOverrideEdit(
                                        userGroupData.userGroup,
                                        override
                                      )
                                    }
                                    onDelete={() =>
                                      handleOverrideDelete(
                                        userGroupData.userGroup,
                                        override.targetGroup
                                      )
                                    }
                                  />
                                ),
                              },
                            ]}
                          />
                        </div>
                      )}
                    </CollapsibleContent>
                  </div>
                </Collapsible>
              ))}
            </div>
          )}
        </div>
      </CardContent>

      {/* Add user group dialog */}
      <Dialog
        open={userGroupDialogOpen}
        onOpenChange={setUserGroupDialogOpen}
        title={t('Add user group')}
        description={t(
          'Create a new user group to configure ratio overrides for.'
        )}
        contentHeight='auto'
        bodyClassName='space-y-4'
        footer={
          <>
            <Button
              variant='outline'
              onClick={() => setUserGroupDialogOpen(false)}
            >
              {t('Cancel')}
            </Button>
            <Button onClick={handleUserGroupSave} disabled={!userGroupInput}>
              {t('Add')}
            </Button>
          </>
        }
      >
        <div className='space-y-4 py-4'>
          <div className='space-y-2'>
            <Label>{t('User group name')}</Label>
            <GroupNameSelect
              className='w-full'
              options={registryNames}
              value={userGroupInput}
              placeholder={t('Select a group')}
              onValueChange={setUserGroupInput}
            />
          </div>
        </div>
      </Dialog>

      <GroupOverrideDialog
        open={overrideDialogOpen}
        onOpenChange={setOverrideDialogOpen}
        onSave={handleOverrideSave}
        editData={overrideEditData}
        userGroup={overrideUserGroup}
        groupOptions={registryNames}
        baseRatioByName={baseRatioByName}
      />
    </Card>
  )
}

type GroupOverrideDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSave: (targetGroup: string, ratio: number, oldTargetGroup?: string) => void
  editData: GroupOverride | null
  userGroup: string | null
  groupOptions: string[]
  baseRatioByName: Map<string, number>
}

function GroupOverrideDialog({
  open,
  onOpenChange,
  onSave,
  editData,
  userGroup,
  groupOptions,
  baseRatioByName,
}: GroupOverrideDialogProps) {
  const { t } = useTranslation()
  const [targetGroup, setTargetGroup] = useState<string | null>(null)
  const [ratio, setRatio] = useState('')

  useEffect(() => {
    if (!open) {
      setTargetGroup(null)
      setRatio('')
      return
    }

    setTargetGroup(editData?.targetGroup ?? null)
    setRatio(editData ? String(editData.ratio) : '')
  }, [editData, open])

  const baseRatio = targetGroup ? baseRatioByName.get(targetGroup) : undefined

  const handleSave = () => {
    if (!targetGroup || !ratio.trim()) return
    const parsedRatio = Number.parseFloat(ratio)
    if (Number.isNaN(parsedRatio)) return

    onSave(targetGroup, parsedRatio, editData?.targetGroup)
    setTargetGroup(null)
    setRatio('')
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={editData ? t('Edit ratio override') : t('Add ratio override')}
      description={
        userGroup
          ? t(
              'Configure a custom ratio for "{{userGroup}}" users when using a specific token group.',
              { userGroup }
            )
          : t(
              'Configure a custom ratio for when users use a specific token group.'
            )
      }
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button variant='outline' onClick={() => onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button onClick={handleSave}>
            {editData ? t('Update') : t('Add')}
          </Button>
        </>
      }
    >
      <div className='space-y-4 py-4'>
        <div className='space-y-2'>
          <Label>{t('Billing group')}</Label>
          <GroupNameSelect
            className='w-full'
            options={groupOptions}
            value={targetGroup}
            placeholder={t('Select a group')}
            onValueChange={setTargetGroup}
          />
          <p className='text-muted-foreground text-xs'>
            {t('The token group that will have a custom ratio')}
          </p>
        </div>
        <div className='space-y-2'>
          <Label>{t('Ratio')}</Label>
          <Input
            value={ratio}
            onChange={(e) => {
              const val = e.target.value
              if (val === '' || !Number.isNaN(Number.parseFloat(val))) {
                setRatio(val)
              }
            }}
            placeholder={baseRatio === undefined ? '0.9' : String(baseRatio)}
          />
          <p className='text-muted-foreground text-xs'>
            {baseRatio !== undefined
              ? t('(instead of {{ratio}})', { ratio: baseRatio })
              : t(
                  'Multiplier applied when {{userGroup}} uses {{targetGroup}}',
                  {
                    userGroup: userGroup || t('this user group'),
                    targetGroup: targetGroup || t('this token group'),
                  }
                )}
          </p>
        </div>
      </div>
    </Dialog>
  )
}

type GroupDetailSheetProps = {
  groupName: string | null
  onOpenChange: (open: boolean) => void
  registry: RegistryEntry[]
  topupGroupRatio: string
  userUsableGroups: string
  groupGroupRatio: string
  /** 分组分类映射的 JSON 字符串，用于在详情里展示该分组的广场分类喵。 */
  modelSquareGroupCategories: string
  autoGroups: string[]
  groupSpecialUsableGroup: string
}

type VisibilityRule = {
  userGroup: string
  visible: boolean
  description: string
}

function parseSpecialGroupKey(rawKey: string): {
  visible: boolean
  groupName: string
} {
  if (rawKey.startsWith('-:')) {
    return { visible: false, groupName: rawKey.slice(2) }
  }
  if (rawKey.startsWith('+:')) {
    return { visible: true, groupName: rawKey.slice(2) }
  }
  return { visible: true, groupName: rawKey }
}

function GroupDetailSheet(props: GroupDetailSheetProps) {
  const { t } = useTranslation()
  const name = props.groupName

  const detail = useMemo(() => {
    if (!name) return null

    const entry = props.registry.find((item) => item.name === name)
    const topupMap = parseRatioMap(props.topupGroupRatio)
    const usableMap = parseUsableMap(props.userUsableGroups)
    const overrideMap = parseNestedRatioMap(props.groupGroupRatio)
    const specialMap = safeJsonParse<Record<string, Record<string, string>>>(
      props.groupSpecialUsableGroup,
      { fallback: {}, silent: true }
    )

    // Overrides that apply when other user groups bill as this group
    const incomingOverrides: { userGroup: string; ratio: number }[] = []
    for (const [userGroup, overrides] of Object.entries(overrideMap)) {
      if (Object.hasOwn(overrides, name)) {
        incomingOverrides.push({ userGroup, ratio: overrides[name] })
      }
    }

    // Overrides that apply when users of this group bill as other groups
    const outgoingOverrides = Object.entries(overrideMap[name] ?? {}).map(
      ([targetGroup, ratio]) => ({ targetGroup, ratio })
    )

    // Visibility rules targeting this group
    const visibilityRules: VisibilityRule[] = []
    for (const [userGroup, inner] of Object.entries(specialMap)) {
      if (typeof inner !== 'object' || inner === null) continue
      for (const [rawKey, desc] of Object.entries(inner)) {
        const parsed = parseSpecialGroupKey(rawKey)
        if (parsed.groupName !== name) continue
        visibilityRules.push({
          userGroup,
          visible: parsed.visible,
          description: typeof desc === 'string' ? desc : '',
        })
      }
    }

    const autoIndex = props.autoGroups.indexOf(name)
    // 解析分组分类映射，用于在详情里展示该分组所属的模型广场分类喵。
    const categoryMap = parseGroupCategories(props.modelSquareGroupCategories)

    return {
      ratio: entry?.ratio,
      topupRatio: Object.hasOwn(topupMap, name) ? String(topupMap[name]) : null,
      selectable: Object.hasOwn(usableMap, name),
      description: String(usableMap[name] ?? ''),
      // 喵~防御：分组没有配置分类时返回 null，界面显示为「未分类」喵。
      category: Object.hasOwn(categoryMap, name) ? categoryMap[name] : null,
      incomingOverrides,
      outgoingOverrides,
      visibilityRules,
      autoIndex,
    }
  }, [
    name,
    props.registry,
    props.topupGroupRatio,
    props.userUsableGroups,
    props.groupGroupRatio,
    // 分类映射变化时重新计算详情，保证抽屉里的分类展示实时同步喵。
    props.modelSquareGroupCategories,
    props.autoGroups,
    props.groupSpecialUsableGroup,
  ])

  return (
    <Sheet open={name !== null} onOpenChange={props.onOpenChange}>
      <SheetContent
        side='right'
        className={sideDrawerContentClassName('sm:max-w-lg')}
      >
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>
            {t('Group details')}
            {name ? `: ${name}` : ''}
          </SheetTitle>
          <SheetDescription>
            {t('Everything configured for this group, in one place.')}
          </SheetDescription>
        </SheetHeader>

        {detail && (
          <div className={sideDrawerFormClassName('gap-5')}>
            <section className='space-y-2'>
              <h3 className='text-sm font-semibold'>{t('Overview')}</h3>
              <dl className='space-y-1.5 text-sm'>
                <div className='flex justify-between'>
                  <dt className='text-muted-foreground'>{t('Ratio')}</dt>
                  <dd className='font-medium'>{detail.ratio ?? '-'}</dd>
                </div>
                <div className='flex justify-between'>
                  <dt className='text-muted-foreground'>{t('Top-up ratio')}</dt>
                  <dd className='font-medium'>
                    {detail.topupRatio ?? t('Not set')}
                  </dd>
                </div>
                <div className='flex justify-between'>
                  <dt className='text-muted-foreground'>
                    {t('User selectable')}
                  </dt>
                  <dd className='font-medium'>
                    {detail.selectable ? t('Yes') : t('No')}
                  </dd>
                </div>
                {detail.selectable && detail.description && (
                  <div className='flex justify-between gap-4'>
                    <dt className='text-muted-foreground'>
                      {t('Description')}
                    </dt>
                    <dd className='text-right font-medium'>
                      {detail.description}
                    </dd>
                  </div>
                )}
                {/* 展示该分组在模型广场所属的分类，未配置时显示「未分类」喵。 */}
                <div className='flex justify-between gap-4'>
                  <dt className='text-muted-foreground'>
                    {t('Model plaza category')}
                  </dt>
                  <dd className='text-right font-medium'>
                    {detail.category ?? t('Uncategorized')}
                  </dd>
                </div>
                <div className='flex justify-between'>
                  <dt className='text-muted-foreground'>
                    {t('Auto assignment order')}
                  </dt>
                  <dd className='font-medium'>
                    {detail.autoIndex >= 0
                      ? t('Position {{position}}', {
                          position: detail.autoIndex + 1,
                        })
                      : t('Not included')}
                  </dd>
                </div>
              </dl>
            </section>

            <section className='space-y-2'>
              <h3 className='text-sm font-semibold'>
                {t('Ratio overrides when billed as this group')}
              </h3>
              {detail.incomingOverrides.length === 0 ? (
                <p className='text-muted-foreground text-sm'>{t('None')}</p>
              ) : (
                <ul className='space-y-1 text-sm'>
                  {detail.incomingOverrides.map((item) => (
                    <li
                      key={item.userGroup}
                      className='flex justify-between rounded-md border px-3 py-1.5'
                    >
                      <span>
                        {t('Users in {{group}}', { group: item.userGroup })}
                      </span>
                      <span className='font-medium'>{item.ratio}</span>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section className='space-y-2'>
              <h3 className='text-sm font-semibold'>
                {t('Ratio overrides for users of this group')}
              </h3>
              {detail.outgoingOverrides.length === 0 ? (
                <p className='text-muted-foreground text-sm'>{t('None')}</p>
              ) : (
                <ul className='space-y-1 text-sm'>
                  {detail.outgoingOverrides.map((item) => (
                    <li
                      key={item.targetGroup}
                      className='flex justify-between rounded-md border px-3 py-1.5'
                    >
                      <span>
                        {t('When billed as {{group}}', {
                          group: item.targetGroup,
                        })}
                      </span>
                      <span className='font-medium'>{item.ratio}</span>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section className='space-y-2'>
              <h3 className='text-sm font-semibold'>
                {t('Special visibility rules')}
              </h3>
              {detail.visibilityRules.length === 0 ? (
                <p className='text-muted-foreground text-sm'>{t('None')}</p>
              ) : (
                <ul className='space-y-1 text-sm'>
                  {detail.visibilityRules.map((rule) => (
                    <li
                      key={`${rule.userGroup}-${rule.visible}`}
                      className='flex items-center justify-between rounded-md border px-3 py-1.5'
                    >
                      <span>
                        {rule.visible
                          ? t('Extra visible to {{group}}', {
                              group: rule.userGroup,
                            })
                          : t('Hidden from {{group}}', {
                              group: rule.userGroup,
                            })}
                      </span>
                      <StatusBadge
                        variant={rule.visible ? 'info' : 'danger'}
                        copyable={false}
                      >
                        {rule.visible ? t('Visible') : t('Hidden')}
                      </StatusBadge>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>
        )}
      </SheetContent>
    </Sheet>
  )
}
