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
import { CheckCircle2, Upload } from 'lucide-react'
import { type ChangeEvent, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'

import { SettingsSwitchField } from '../components/settings-form-layout'

export interface AlipaySettingsValues {
  AlipayEnabled: boolean
  AlipaySandbox: boolean
  AlipaySignMode: string
  AlipayAppId: string
  AlipayPrivateKey: string
  AlipayAppCert: string
  AlipayPublicCert: string
  AlipayRootCert: string
  AlipayPublicKey: string
  AlipayUnitPrice: number
  AlipayMinTopUp: number
}

export interface AlipaySettingsSectionProps {
  values: AlipaySettingsValues
  privateKeyConfigured: boolean
  publicKeyConfigured: boolean
  onValueChange: <K extends keyof AlipaySettingsValues>(
    key: K,
    value: AlipaySettingsValues[K]
  ) => void
}

const MAX_CERT_FILE_BYTES = 128 * 1024

interface CertFileFieldProps {
  id: string
  label: string
  description: string
  placeholder: string
  accept: string
  value: string
  configuredHint?: boolean
  onChange: (nextValue: string) => void
}

function CertTextField(props: CertFileFieldProps) {
  const { t } = useTranslation()
  const inputRef = useRef<HTMLInputElement | null>(null)

  const handleFileImport = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) {
      return
    }
    if (file.size > MAX_CERT_FILE_BYTES) {
      toast.error(t('Certificate file must be 128 KB or smaller'))
      return
    }
    try {
      const content = await file.text()
      props.onChange(content.trim())
      toast.success(t('Certificate file loaded into form'))
    } catch {
      toast.error(t('Failed to read certificate file'))
    }
  }

  const hasContent = props.value.trim().length > 0
  const showSavedBadge = Boolean(props.configuredHint) || hasContent

  return (
    <div className='grid gap-1.5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex items-center gap-2'>
          <Label htmlFor={props.id}>{props.label}</Label>
          {showSavedBadge && (
            <span className='inline-flex items-center gap-1 rounded bg-emerald-500/10 px-1.5 py-0.5 text-[11px] font-medium text-emerald-600 dark:text-emerald-400'>
              <CheckCircle2 className='h-3 w-3' aria-hidden='true' />
              {t('Configured')}
            </span>
          )}
        </div>
        <div>
          <input
            ref={inputRef}
            type='file'
            accept={props.accept}
            onChange={(e) => {
              void handleFileImport(e)
            }}
            className='hidden'
          />
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => inputRef.current?.click()}
            className='h-7 gap-1.5 px-2.5 text-xs'
          >
            <Upload className='h-3 w-3' aria-hidden='true' />
            {t('Import file')}
          </Button>
        </div>
      </div>
      <Textarea
        id={props.id}
        rows={3}
        value={props.value}
        placeholder={props.placeholder}
        onChange={(event) => props.onChange(event.target.value)}
        className='font-mono text-xs'
      />
      <p className='text-muted-foreground text-xs'>{props.description}</p>
    </div>
  )
}

export function AlipaySettingsSection(props: AlipaySettingsSectionProps) {
  const { t } = useTranslation()
  const signMode =
    props.values.AlipaySignMode === 'key' ? 'key' : 'cert'

  let privateKeyPlaceholder = 'MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSj...'
  if (props.privateKeyConfigured) {
    privateKeyPlaceholder = t(
      'Private key saved on server; leave blank to keep existing key'
    )
  }

  let publicKeyPlaceholder = 'MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA...'
  if (props.publicKeyConfigured) {
    publicKeyPlaceholder = t(
      'Alipay public key saved on server; leave blank to keep existing key'
    )
  }

  return (
    <div className='space-y-4 pt-2'>
      <div>
        <h3 className='text-lg font-medium'>{t('Alipay Direct QR Payment')}</h3>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Official Alipay Order QR Code (alipay.trade.precreate) integration with public certificate verification.'
          )}
        </p>
      </div>

      <Alert>
        <AlertDescription className='text-xs'>
          {t(
            'Import the 3 .crt public certificate files downloaded from Alipay Open Platform and paste your application private key. No server certificate file mounting is required.'
          )}
        </AlertDescription>
      </Alert>

      <div className='grid gap-4 sm:grid-cols-2'>
        <SettingsSwitchField
          checked={props.values.AlipayEnabled}
          onCheckedChange={(checked) =>
            props.onValueChange('AlipayEnabled', checked)
          }
          label={t('Enable Alipay QR Payment')}
          className='py-0'
        />
        <SettingsSwitchField
          checked={props.values.AlipaySandbox}
          onCheckedChange={(checked) =>
            props.onValueChange('AlipaySandbox', checked)
          }
          label={t('Sandbox mode')}
          className='py-0'
        />
      </div>

      <div className='grid gap-4 sm:grid-cols-2'>
        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-app-id'>{t('Alipay AppID')}</Label>
          <Input
            id='alipay-app-id'
            value={props.values.AlipayAppId}
            placeholder='2021006107660379'
            onChange={(event) =>
              props.onValueChange('AlipayAppId', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t('16-digit AppID from Alipay Open Platform console')}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-sign-mode'>{t('Signature Mode')}</Label>
          <Select
            value={signMode}
            onValueChange={(val) => {
              if (val === 'cert' || val === 'key') {
                props.onValueChange('AlipaySignMode', val)
              }
            }}
          >
            <SelectTrigger id='alipay-sign-mode'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value='cert'>
                  {t('Public Certificate Mode (.crt, Recommended)')}
                </SelectItem>
                <SelectItem value='key'>
                  {t('Public Key Mode (Plain RSA2 Key)')}
                </SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <p className='text-muted-foreground text-xs'>
            {t('Alipay Order QR Code requires Public Certificate Mode')}
          </p>
        </div>
      </div>

      <div className='grid gap-4 sm:grid-cols-2'>
        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-unit-price'>
            {t('Alipay Unit Price (CNY / USD)')}
          </Label>
          <Input
            id='alipay-unit-price'
            type='number'
            min={0}
            step='0.01'
            value={props.values.AlipayUnitPrice}
            onChange={(event) => {
              const parsed = Number.parseFloat(event.target.value)
              props.onValueChange(
                'AlipayUnitPrice',
                Number.isFinite(parsed) && parsed >= 0 ? parsed : 0
              )
            }}
          />
          <p className='text-muted-foreground text-xs'>
            {t(
              'Set to 0 to automatically reuse the General Price (CNY / USD) setting'
            )}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-min-topup'>{t('Minimum Top-up')}</Label>
          <Input
            id='alipay-min-topup'
            type='number'
            min={1}
            step={1}
            value={props.values.AlipayMinTopUp}
            onChange={(event) => {
              const parsed = Number.parseInt(event.target.value, 10)
              props.onValueChange(
                'AlipayMinTopUp',
                Number.isFinite(parsed) && parsed >= 1 ? parsed : 1
              )
            }}
          />
          <p className='text-muted-foreground text-xs'>
            {t('Minimum top-up units required for Alipay QR orders')}
          </p>
        </div>
      </div>

      <CertTextField
        id='alipay-private-key'
        label={t('Application Private Key')}
        description={t(
          'RSA2 (PKCS8 or PKCS1) private key generated locally alongside your CSR file'
        )}
        placeholder={privateKeyPlaceholder}
        accept='.txt,.pem,.key'
        value={props.values.AlipayPrivateKey}
        configuredHint={props.privateKeyConfigured}
        onChange={(next) => props.onValueChange('AlipayPrivateKey', next)}
      />

      {signMode === 'cert' ? (
        <div className='space-y-4'>
          <CertTextField
            id='alipay-app-cert'
            label={t('Application Public Certificate (appCertPublicKey.crt)')}
            description={t(
              'Import appCertPublicKey_*.crt downloaded from Alipay Open Platform'
            )}
            placeholder='-----BEGIN CERTIFICATE-----'
            accept='.crt,.pem,.cer'
            value={props.values.AlipayAppCert}
            onChange={(next) => props.onValueChange('AlipayAppCert', next)}
          />

          <CertTextField
            id='alipay-public-cert'
            label={t('Alipay Public Certificate (alipayCertPublicKey_RSA2.crt)')}
            description={t(
              'Import alipayCertPublicKey_RSA2.crt downloaded from Alipay Open Platform'
            )}
            placeholder='-----BEGIN CERTIFICATE-----'
            accept='.crt,.pem,.cer'
            value={props.values.AlipayPublicCert}
            onChange={(next) => props.onValueChange('AlipayPublicCert', next)}
          />

          <CertTextField
            id='alipay-root-cert'
            label={t('Alipay Root Certificate (alipayRootCert.crt)')}
            description={t(
              'Import alipayRootCert.crt downloaded from Alipay Open Platform'
            )}
            placeholder='-----BEGIN CERTIFICATE-----'
            accept='.crt,.pem,.cer'
            value={props.values.AlipayRootCert}
            onChange={(next) => props.onValueChange('AlipayRootCert', next)}
          />
        </div>
      ) : (
        <CertTextField
          id='alipay-public-key'
          label={t('Alipay Public Key')}
          description={t(
            'Plain RSA2 Alipay public key string (used only in Public Key Mode)'
          )}
          placeholder={publicKeyPlaceholder}
          accept='.txt,.pem,.pub'
          value={props.values.AlipayPublicKey}
          configuredHint={props.publicKeyConfigured}
          onChange={(next) => props.onValueChange('AlipayPublicKey', next)}
        />
      )}
    </div>
  )
}
