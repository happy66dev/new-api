import { SettingsPage } from '../components/settings-page'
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
import type { VirtualModelSettings } from '../types'
import {
  VIRTUAL_MODEL_DEFAULT_SECTION,
  getVirtualModelSectionContent,
  getVirtualModelSectionMeta,
} from './section-registry.tsx'

const defaultVirtualModelSettings: VirtualModelSettings = {
  // 用户虚拟模型功能默认开启，与后端默认写入的 UserVirtualModelEnabled 保持一致喵。
  UserVirtualModelEnabled: true,
  // 最低重试间隔默认 1 秒，与后端 DefaultVirtualModelRetryMinIntervalSeconds 保持一致喵。
  VirtualModelRetryMinIntervalSeconds: 1,
  // 上游尝试上限默认 32 次，与后端 GetUpstreamAttemptLimit 的兜底值保持一致喵。
  VirtualModelUpstreamAttemptLimit: 32,
}

export function VirtualModelSettings() {
  return (
    <SettingsPage
      routePath='/_authenticated/system-settings/virtual-models/$section'
      defaultSettings={defaultVirtualModelSettings}
      defaultSection={VIRTUAL_MODEL_DEFAULT_SECTION}
      getSectionContent={getVirtualModelSectionContent}
      getSectionMeta={getVirtualModelSectionMeta}
    />
  )
}
