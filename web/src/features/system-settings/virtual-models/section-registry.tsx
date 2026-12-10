import type { VirtualModelSettings } from '../types'
import { createSectionRegistry } from '../utils/section-registry'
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
import { VirtualModelSection } from './virtual-model-section'

const VIRTUAL_MODEL_SECTIONS = [
  {
    id: 'execution-limits',
    titleKey: 'Execution Limits',
    build: (settings: VirtualModelSettings) => (
      <VirtualModelSection
        defaultValues={{
          // 用户（个人）虚拟模型功能开关喵。
          UserVirtualModelEnabled: settings.UserVirtualModelEnabled,
          // 失败重试最低间隔，单位：秒喵。
          VirtualModelRetryMinIntervalSeconds:
            settings.VirtualModelRetryMinIntervalSeconds,
          // 单请求上游调用次数上限，单位：次喵。
          VirtualModelUpstreamAttemptLimit:
            settings.VirtualModelUpstreamAttemptLimit,
        }}
      />
    ),
  },
] as const

export type VirtualModelSectionId =
  (typeof VIRTUAL_MODEL_SECTIONS)[number]['id']

const virtualModelRegistry = createSectionRegistry<
  VirtualModelSectionId,
  VirtualModelSettings
>({
  sections: VIRTUAL_MODEL_SECTIONS,
  defaultSection: 'execution-limits',
  basePath: '/system-settings/virtual-models',
  urlStyle: 'path',
})

export const VIRTUAL_MODEL_SECTION_IDS = virtualModelRegistry.sectionIds
export const VIRTUAL_MODEL_DEFAULT_SECTION = virtualModelRegistry.defaultSection
export const getVirtualModelSectionContent =
  virtualModelRegistry.getSectionContent
export const getVirtualModelSectionMeta = virtualModelRegistry.getSectionMeta
export const getVirtualModelSectionNavItems =
  virtualModelRegistry.getSectionNavItems
