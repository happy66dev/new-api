/*
 Copyright (C) 2023-2026 QuantumNous
 
 This program is free software: you can redistribute it and/or modify
 it under the terms of the GNU Affero General Public License as published by
 the Free Software Foundation, either version 3 of the License, or
 (at your option) any later version.
*/
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getGlobalVirtualModels, getVirtualModelStatus, getVirtualModels, type VirtualModelScope } from '@/features/virtual-models/api'
import { VirtualModelAnomalyDialog } from '@/features/virtual-models/components/virtual-model-anomaly-dialog'
import { VirtualModelBindingsEditor } from '@/features/virtual-models/components/virtual-model-bindings-editor'
import { VirtualModelCandidatesEditor } from '@/features/virtual-models/components/virtual-model-candidates-editor'
import { VirtualModelCloneDialog } from '@/features/virtual-models/components/virtual-model-clone-dialog'
import { VirtualModelDeleteDialog } from '@/features/virtual-models/components/virtual-model-dialogs'
import { VirtualModelDrawer } from '@/features/virtual-models/components/virtual-model-drawer'
import { VirtualModelGlobalSummary } from '@/features/virtual-models/components/virtual-model-global-summary'
import { VirtualModelImportDialog } from '@/features/virtual-models/components/virtual-model-import-dialog'
import { VirtualModelShareDialog } from '@/features/virtual-models/components/virtual-model-share-dialog'
import { VirtualModelGlobalFailureRulesEditor } from '@/features/virtual-models/components/virtual-model-global-failure-rules-editor'
import { VirtualModelOverviewStatus } from '@/features/virtual-models/components/virtual-model-overview-status'
import { useVirtualModelAnomalies } from '@/features/virtual-models/hooks/use-virtual-model-anomalies'
import { useIsAdmin } from '@/hooks/use-admin'

export function VirtualModels() {
  const { t } = useTranslation()
  const isAdmin = useIsAdmin()
  // scope 记录管理员选择查看的范围；普通用户没有切换入口，状态也只会被解析成个人范围喵。
  const [scope, setScope] = useState<VirtualModelScope>('personal')
  const [selectedModelId, setSelectedModelId] = useState<number | null>(null)
  const [isDrawerOpen, setIsDrawerOpen] = useState(false)
  const [isDeleteDialogOpen, setIsDeleteDialogOpen] = useState(false)
  // 克隆弹窗只在全局范围出现，用于复制一个全局虚拟模型方便批量创建喵。
  const [isCloneDialogOpen, setIsCloneDialogOpen] = useState(false)
  // 分享码弹窗与导入弹窗互不依赖：分享针对当前选中模型，导入不依赖任何已有模型喵。
  const [isShareDialogOpen, setIsShareDialogOpen] = useState(false)
  const [isImportDialogOpen, setIsImportDialogOpen] = useState(false)
  const [editingModelId, setEditingModelId] = useState<number | null>(null)
  // activeTab 记录当前选项卡；Overview 候选摘要行可跳转到候选链选项卡喵。
  const [activeTab, setActiveTab] = useState<string>('overview')
  // activeScope 是最终生效的范围：喵~防御，非管理员即使状态被改动也只会请求个人接口喵。
  const activeScope: VirtualModelScope = isAdmin ? scope : 'personal'
  const isGlobalScope = activeScope === 'global'
  const virtualModelsQuery = useQuery({
    queryKey: ['virtual-models', activeScope],
    // 全局范围读取管理员列表；两种范围共用同一个查询键前缀，保存后统一失效刷新喵。
    queryFn: () => (isGlobalScope ? getGlobalVirtualModels() : getVirtualModels()),
  })
  // 用 useMemo 稳定模型数组引用：数据未加载时返回同一个空数组，避免每次渲染都触发选中项校正 effect 喵。
  const virtualModels = useMemo(
    () => virtualModelsQuery.data?.data ?? [],
    [virtualModelsQuery.data]
  )
  // 列表刷新后保留仍存在的选择；已删除的选项回退到第一个模型喵。
  useEffect(() => {
    if (selectedModelId !== null && !virtualModels.some((item) => item.id === selectedModelId)) {
      setSelectedModelId(virtualModels[0]?.id ?? null)
    }
  }, [selectedModelId, virtualModels])
  const selectedModel = virtualModels.find((item) => item.id === selectedModelId) ?? virtualModels[0]
  const editingModel = editingModelId !== null ? virtualModels.find((item) => item.id === editingModelId) ?? null : null
  // selectedModelID 在没有选中模型时为零占位；查询在未选中时被禁用，不会用零编号发请求喵。
  const selectedModelID = selectedModel?.id ?? 0
  const virtualModelStatusQuery = useQuery({
    queryKey: ['virtual-models', activeScope, selectedModelID, 'status'],
    queryFn: () => getVirtualModelStatus(selectedModelID, activeScope),
    enabled: Boolean(selectedModel),
    // 喵~防御：状态卡片自带内联错误展示，失败时不得再走全局错误弹窗，
    // 否则切换/删除模型时在途的状态请求会把「虚拟模型不存在」弹到界面右上角喵。
    meta: { errorToast: false },
    // 实时概览：Overview / Runtime Status 选项卡打开时每 3 秒轮询当前请求数与调用链喵。
    refetchInterval:
      selectedModel && (activeTab === 'overview' || activeTab === 'status')
        ? 3000
        : false,
  })
  const virtualModelStatus = virtualModelStatusQuery.data?.data
  // 候选被动变化未读异常：列表卡片红点与异常提醒弹层共用这一份数据喵。
  const { unreadByModelId } = useVirtualModelAnomalies()

  const openCreateDrawer = () => {
    // 创建模式不绑定任何已有模型喵。
    setEditingModelId(null)
    setIsDrawerOpen(true)
  }

  const openEditDrawer = () => {
    // 没有选中模型时不打开编辑抽屉喵。
    if (!selectedModel) return
    setEditingModelId(selectedModel.id)
    setIsDrawerOpen(true)
  }

  // handleScopeChange 在个人与全局范围之间切换，并清空与上一个范围绑定的界面状态喵。
  const handleScopeChange = (nextScope: string) => {
    // 喵~防御：只有管理员能进入全局范围，其余取值一律回到个人范围喵。
    const resolvedScope: VirtualModelScope = nextScope === 'global' && isAdmin ? 'global' : 'personal'
    if (resolvedScope === scope) return
    setScope(resolvedScope)
    // 切换范围后旧编号不再有效，清空选中、编辑与弹窗状态避免跨范围误操作喵。
    setSelectedModelId(null)
    setEditingModelId(null)
    setActiveTab('overview')
    setIsDrawerOpen(false)
    setIsDeleteDialogOpen(false)
    setIsCloneDialogOpen(false)
    setIsShareDialogOpen(false)
  }

  const handleDeletedModel = (deletedModelID: number) => {
    // 删除后清空对应的选中与编辑状态，避免引用不存在的模型喵。
    setSelectedModelId((currentSelectedModelID) =>
      currentSelectedModelID === deletedModelID ? null : currentSelectedModelID
    )
    setEditingModelId((currentEditingModelID) =>
      currentEditingModelID === deletedModelID ? null : currentEditingModelID
    )
  }

  // refreshSelectedModel 触发列表刷新，供各选项卡保存后同步最新模型版本喵。
  const refreshSelectedModel = () => {
    void virtualModelsQuery.refetch()
    void virtualModelStatusQuery.refetch()
  }

  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>{t('Virtual Models')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {/* 导入是个人范围的全局入口：用户手上只有一枚分享码时不必先有模型喵。 */}
        {!isGlobalScope && (
          <Button size='sm' variant='outline' onClick={() => setIsImportDialogOpen(true)}>{t('Import plan')}</Button>
        )}
        <Button size='sm' onClick={openCreateDrawer}>{t('Create virtual model')}</Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-3'>
          {/* 范围切换只对管理员可见；普通用户只看到个人虚拟模型喵。 */}
          {isAdmin && (
            <Tabs value={activeScope} onValueChange={(value) => handleScopeChange(String(value))}>
              <TabsList>
                <TabsTrigger value='personal'>{t('Personal virtual models')}</TabsTrigger>
                <TabsTrigger value='global'>{t('Global virtual models')}</TabsTrigger>
              </TabsList>
            </Tabs>
          )}
          <div className='flex min-h-0 flex-1 flex-col gap-4 lg:flex-row'>
            <div className='min-h-0 w-full overflow-auto rounded-md border lg:w-80'>
              {virtualModelsQuery.isLoading && <p className='p-4 text-sm text-muted-foreground'>{t('Loading')}</p>}
              {virtualModelsQuery.isError && <p className='p-4 text-sm text-destructive'>{t('Unable to load virtual models')}</p>}
              {!virtualModelsQuery.isLoading && !virtualModelsQuery.isError && virtualModels.length === 0 && (
                <p className='p-4 text-sm text-muted-foreground'>{t('No virtual models configured')}</p>
              )}
              {virtualModels.map((item) => (
                <button
                  className='flex w-full items-center justify-between border-b px-4 py-3 text-left hover:bg-muted/50'
                  key={item.id}
                  onClick={() => setSelectedModelId(item.id)}
                  type='button'
                >
                  <span className='flex min-w-0 items-center gap-2'>
                    {/* 异常扫描只覆盖个人虚拟模型，全局范围不展示红点喵。 */}
                    {!isGlobalScope && unreadByModelId.has(item.id) && (
                      <span className='size-2 shrink-0 rounded-full bg-red-500' aria-hidden='true' />
                    )}
                    <span className='truncate'>{item.display_name || item.normalized_name}</span>
                  </span>
                  <div className='flex shrink-0 items-center gap-2'>
                    <Badge variant={item.enabled ? 'default' : 'secondary'}>{item.enabled ? t('Enabled') : t('Disabled')}</Badge>
                    <Badge variant='outline'>{item.candidates?.length ?? 0}</Badge>
                  </div>
                </button>
              ))}
            </div>
            <div className='min-h-0 flex-1 overflow-auto'>
              {selectedModel ? (
                <Tabs
                  value={activeTab}
                  onValueChange={(value) => setActiveTab(String(value))}
                >
                  <TabsList className='max-w-full flex-wrap justify-start'>
                    <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
                    <TabsTrigger value='candidates'>{t('Candidate Chain')}</TabsTrigger>
                    <TabsTrigger value='failure-rules'>{t('Failure Rules')}</TabsTrigger>
                    {/* API Key 授权是个人模型的属主隔离机制，全局模型不使用喵。 */}
                    {!isGlobalScope && <TabsTrigger value='bindings'>{t('API Key Authorization')}</TabsTrigger>}
                    <TabsTrigger value='status'>{t('Runtime Status')}</TabsTrigger>
                  </TabsList>
                  <TabsContent className='mt-4' value='overview'>
                    <div className='space-y-2 rounded-md border p-4'>
                      <div className='flex flex-wrap items-center justify-between gap-3'>
                        <div>
                          <h2 className='text-lg font-semibold'>{selectedModel.display_name}</h2>
                          {/* 模型 ID 前增加「模型ID」标签，并提供一键复制完整虚拟模型名喵。 */}
                          <div className='flex items-center gap-1'>
                            <p className='text-sm text-muted-foreground'>
                              {t('Model ID: {{name}}', { name: `virtual/${selectedModel.normalized_name}` })}
                            </p>
                            <CopyButton
                              aria-label={t('Copy model ID')}
                              className='size-6'
                              iconClassName='size-3.5'
                              tooltip={t('Copy model ID')}
                              value={`virtual/${selectedModel.normalized_name}`}
                            />
                          </div>
                        </div>
                        <div className='flex gap-2'>
                          {/* 分享针对当前选中的个人模型；克隆针对当前选中的全局模型喵。 */}
                          {!isGlobalScope && (
                            <Button size='sm' variant='outline' onClick={() => setIsShareDialogOpen(true)}>{t('Share plan')}</Button>
                          )}
                          {isGlobalScope && (
                            <Button size='sm' variant='outline' onClick={() => setIsCloneDialogOpen(true)}>{t('Clone')}</Button>
                          )}
                          <Button size='sm' variant='outline' onClick={openEditDrawer}>{t('Edit')}</Button>
                          <Button size='sm' variant='destructive' onClick={() => setIsDeleteDialogOpen(true)}>{t('Delete')}</Button>
                        </div>
                      </div>
                      <p className='text-sm'>{t('Candidate count')}: {selectedModel.candidates?.length ?? 0}</p>
                      {/* 全局范围额外展示广场、计费与统计配置摘要，完整编辑在抽屉的模型广场选项卡喵。 */}
                      {isGlobalScope && <VirtualModelGlobalSummary model={selectedModel} />}
                    </div>
                    {/* 基本信息下方的核心指标卡（overview 变体：指标 + 最近调用）喵。 */}
                    <div className='mt-4'>
                      {/* 喵~防御：按作用域与模型编号重挂载，切换模型后残留的候选抽屉不会用旧候选编号去查新模型喵。 */}
                      <VirtualModelOverviewStatus
                        key={`overview-${activeScope}-${selectedModel.id}`}
                        modelID={selectedModel.id}
                        scope={activeScope}
                        status={virtualModelStatus}
                        loading={virtualModelStatusQuery.isLoading}
                        error={virtualModelStatusQuery.isError}
                        onRefresh={() => void virtualModelStatusQuery.refetch()}
                        variant='overview'
                      />
                    </div>
                  </TabsContent>
                  <TabsContent className='mt-4' value='candidates'>
                    {/* 候选链编辑器自带按作用域与模型编号重挂载的保护，这里不必再传 key 喵。 */}
                    <VirtualModelCandidatesEditor model={selectedModel} scope={activeScope} onSaved={refreshSelectedModel} />
                  </TabsContent>
                  <TabsContent className='mt-4' value='failure-rules'>
                    <VirtualModelGlobalFailureRulesEditor model={selectedModel} scope={activeScope} onSaved={refreshSelectedModel} />
                  </TabsContent>
                  {!isGlobalScope && (
                    <TabsContent className='mt-4' value='bindings'>
                      <VirtualModelBindingsEditor model={selectedModel} onSaved={refreshSelectedModel} />
                    </TabsContent>
                  )}
                  <TabsContent className='mt-4' value='status'>
                    {/* 深度图表与候选健康摘要（runtime 变体）；旧的内联「是否启用/候选数」卡片已删除，刷新由组件自带按钮承担喵。 */}
                    <div className='mt-4'>
                      {/* 喵~防御：同样按作用域与模型编号重挂载，避免切换模型后残留候选抽屉的错配查询喵。 */}
                      <VirtualModelOverviewStatus
                        key={`runtime-${activeScope}-${selectedModel.id}`}
                        modelID={selectedModel.id}
                        scope={activeScope}
                        status={virtualModelStatus}
                        loading={virtualModelStatusQuery.isLoading}
                        error={virtualModelStatusQuery.isError}
                        onRefresh={() => void virtualModelStatusQuery.refetch()}
                        variant='runtime'
                      />
                    </div>
                  </TabsContent>
                </Tabs>
              ) : (
                <p className='p-4 text-sm text-muted-foreground'>{t('Select a virtual model')}</p>
              )}
            </div>
          </div>
        </div>
        <VirtualModelDrawer
          model={editingModel}
          scope={activeScope}
          open={isDrawerOpen}
          onOpenChange={setIsDrawerOpen}
        />
        <VirtualModelDeleteDialog
          model={selectedModel}
          scope={activeScope}
          open={isDeleteDialogOpen}
          onOpenChange={setIsDeleteDialogOpen}
          onDeleted={handleDeletedModel}
        />
        {/* 克隆弹窗只在全局范围挂载，源模型为空时按钮本身也是禁用的喵。 */}
        {isGlobalScope && (
          <VirtualModelCloneDialog
            model={selectedModel ?? null}
            open={isCloneDialogOpen}
            onOpenChange={setIsCloneDialogOpen}
          />
        )}
        {!isGlobalScope && (
          <>
            <VirtualModelShareDialog
              model={selectedModel ?? null}
              open={isShareDialogOpen}
              onOpenChange={setIsShareDialogOpen}
            />
            <VirtualModelImportDialog
              open={isImportDialogOpen}
              onOpenChange={setIsImportDialogOpen}
            />
          </>
        )}
        {/* 被动变化异常提醒始终挂载：它只展示个人模型的异常，常驻挂载才能保持「每次会话只自动弹出一次」的既有行为喵。 */}
        <VirtualModelAnomalyDialog />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
