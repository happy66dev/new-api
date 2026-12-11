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
import { SettingsPage } from '../components/settings-page'
import type { BillingSettings } from '../types'
import {
  BILLING_DEFAULT_SECTION,
  getBillingSectionContent,
  getBillingSectionMeta,
} from './section-registry.tsx'

const defaultBillingSettings: BillingSettings = {
  QuotaForNewUser: 0,
  PreConsumedQuota: 0,
  QuotaForInviter: 0,
  QuotaForInvitee: 0,
  TopUpLink: '',
  'general_setting.docs_link': '',
  'quota_setting.enable_free_model_pre_consume': true,
  'quota_setting.enable_user_transfer': true,
  QuotaPerUnit: 500000,
  USDExchangeRate: 7,
  'general_setting.quota_display_type': 'USD',
  'general_setting.custom_currency_symbol': '¤',
  'general_setting.custom_currency_exchange_rate': 1,
  DisplayInCurrencyEnabled: true,
  DisplayTokenStatEnabled: true,
  ModelPrice: '',
  ModelRatio: '',
  CacheRatio: '',
  CreateCacheRatio: '',
  CompletionRatio: '',
  ImageRatio: '',
  AudioRatio: '',
  AudioCompletionRatio: '',
  ExposeRatioEnabled: false,
  'billing_setting.billing_mode': '{}',
  'billing_setting.billing_expr': '{}',
  'tool_price_setting.prices': '{}',
  TopupGroupRatio: '',
  GroupRatio: '',
  UserUsableGroups: '',
  GroupGroupRatio: '',
  AutoGroups: '',
  AutoGroupDescription: '',
  MaxTokenAutoGroups: 5,
  DefaultUseAutoGroup: false,
  'group_ratio_setting.group_special_usable_group': '{}',
  GroupDefaultModel: '{}',
  GroupRetryTimes: '{}',
  // 分组定制定价三份配置的空态：都是「分组 -> 模型 -> ...」两层对象，空对象表示全站都没配定制喵。
  GroupModelPricing: '{}',
  'billing_setting.group_billing_mode': '{}',
  'billing_setting.group_billing_expr': '{}',
  'console_setting.model_square_visible_groups': '[]',
  // 模型广场分组分类默认空对象，与后端默认值 "{}" 保持一致喵。
  'console_setting.model_square_group_categories': '{}',
  'console_setting.group_access_rules': '[]',
  // 全局分组管理模式默认 legacy，与后端默认值保持一致，升级后行为不变喵。
  'console_setting.group_access_mode': 'legacy',
  PayAddress: '',
  EpayId: '',
  EpayKey: '',
  Price: 7.3,
  MinTopUp: 1,
  CustomCallbackAddress: '',
  PayMethods: '',
  PaymentAnnouncement: '',
  'payment_setting.amount_options': '',
  'payment_setting.amount_discount': '',
  'payment_setting.redemption_purchase_enabled': false,
  'payment_setting.compliance_confirmed': false,
  'payment_setting.compliance_terms_version': '',
  'payment_setting.compliance_confirmed_at': 0,
  'payment_setting.compliance_confirmed_by': 0,
  'payment_setting.compliance_confirmed_ip': '',
  StripeApiSecret: '',
  StripeWebhookSecret: '',
  StripePriceId: '',
  StripeUnitPrice: 8.0,
  StripeMinTopUp: 1,
  StripePromotionCodesEnabled: false,
  CreemApiKey: '',
  CreemWebhookSecret: '',
  CreemTestMode: false,
  CreemProducts: '[]',
  WaffoEnabled: false,
  WaffoApiKey: '',
  WaffoPrivateKey: '',
  WaffoPublicCert: '',
  WaffoSandboxPublicCert: '',
  WaffoSandboxApiKey: '',
  WaffoSandboxPrivateKey: '',
  WaffoSandbox: false,
  WaffoMerchantId: '',
  WaffoCurrency: 'USD',
  WaffoUnitPrice: 1,
  WaffoMinTopUp: 1,
  WaffoNotifyUrl: '',
  WaffoReturnUrl: '',
  WaffoPayMethods: '[]',
  WaffoPancakeMerchantID: '',
  WaffoPancakePrivateKey: '',
  WaffoPancakeReturnURL: '',
  WaffoPancakeUseConfiguredProductPrice: false,
  WaffoPancakeUSDToCurrencyRate: 0,
  WaffoPancakeStoreID: '',
  WaffoPancakeProductID: '',
  MoneroEnabled: false,
  MoneroWalletRPCURL: '',
  MoneroWalletRPCUsername: '',
  MoneroWalletRPCPassword: '',
  MoneroNetwork: 'mainnet',
  MoneroConfirmations: 1,
  MoneroMaxSubaddresses: 10000,
  MoneroUSDToCurrencyRate: 0,
  NowPaymentsEnabled: false,
  NowPaymentsAPIKey: '',
  NowPaymentsIPNSecret: '',
  NowPaymentsAPIBaseURL: 'https://api.nowpayments.io',
  NowPaymentsPayCurrencies: 'btc,usdtbsc',
  NowPaymentsMinTopUp: 1,
  NowPaymentsUSDToCurrencyRate: 0,
  NowPaymentsPaymentExpirationMins: 60,
  'checkin_setting.enabled': false,
  'checkin_setting.min_quota': 1000,
  'checkin_setting.max_quota': 10000,
  'checkin_setting.min_user_quota': 0,
  'checkin_setting.deductible_groups': '',
  'relief_setting.enabled': false,
  'relief_setting.reserve_amount': 1200,
  'relief_setting.balance_threshold_usd': 10,
  'relief_setting.cooldown_hours': 2,
  'relief_setting.grant_amount_usd': 200,
  'autocheckin_setting.enabled': false,
  'autocheckin_setting.data_db_path': 'C:\\AutoCheck\\webui\\data.db',
  'autocheckin_setting.freshness_days': 2,
}

export function BillingSettings() {
  return (
    <SettingsPage
      routePath='/_authenticated/system-settings/billing/$section'
      defaultSettings={defaultBillingSettings}
      defaultSection={BILLING_DEFAULT_SECTION}
      getSectionContent={getBillingSectionContent}
      getSectionMeta={getBillingSectionMeta}
    />
  )
}
