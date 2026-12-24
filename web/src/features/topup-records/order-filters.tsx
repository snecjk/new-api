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
import { Filter, RotateCcw, Calendar, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DateTimePicker } from '@/components/datetime-picker'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TIME_RANGE_PRESETS } from '@/features/dashboard/constants'
import { getRollingDateRange } from '@/lib/time'
import { cn } from '@/lib/utils'

type Filters = { status: string; start_date: string; end_date: string }
const SectionDivider = ({ label }: { label: string }) => (
  <div className='relative'>
    <div className='absolute inset-0 flex items-center'>
      <span className='w-full border-t' />
    </div>
    <div className='relative flex justify-center text-xs uppercase'>
      <span className='bg-background text-muted-foreground px-2'>{label}</span>
    </div>
  </div>
)

export function OrderFilters({
  value,
  apply,
  reset,
}: {
  value: Filters
  reset: () => void
  apply: (value: Filters) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState(value)
  const [selectedRange, setSelectedRange] = useState<number | null>(null)
  const start = draft.start_date ? new Date(draft.start_date) : undefined
  const end = draft.end_date ? new Date(draft.end_date) : undefined
  const invalid = !!(start && end && start > end)
  const options = [
    { value: 'all', label: t('All Status') },
    { value: 'success', label: t('Success') },
    { value: 'pending', label: t('Pending') },
    { value: 'failed', label: t('Failed') },
    { value: 'expired', label: t('Expired') },
  ]
  const count =
    Number(!!value.status) + Number(!!(value.start_date || value.end_date))
  function handleOpenChange(next: boolean) {
    if (next) {
      setDraft(value)
      const span = Date.parse(value.end_date) - Date.parse(value.start_date)
      setSelectedRange(
        TIME_RANGE_PRESETS.find((r) => r.days * 86400000 === span)?.days ?? null
      )
    }
    setOpen(next)
  }
  function handleQuickRange(days: number) {
    const now = new Date()
    now.setSeconds(0, 0)
    const range = getRollingDateRange(days, now)
    setDraft({
      ...draft,
      start_date: range.start.toISOString(),
      end_date: range.end.toISOString(),
    })
    setSelectedRange(days)
  }
  function change(field: 'start_date' | 'end_date', date?: Date) {
    setSelectedRange(null)
    setDraft({ ...draft, [field]: date?.toISOString() ?? '' })
  }
  function handleReset() {
    reset()
    setOpen(false)
  }
  function handleApply() {
    if (!invalid) {
      apply(draft)
      setOpen(false)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={handleOpenChange}
      trigger={
        <Button variant='outline' size='sm'>
          <Filter className='mr-2 h-4 w-4' />
          {t('Filter')} {count > 0 && `(${count})`}
        </Button>
      }
      title={`${t('Top-up Records')} · ${t('Filter')}`}
      description={`${t('Created At')} / ${t('Status')}`}
      contentClassName='max-sm:h-dvh max-sm:w-screen max-sm:max-w-none max-sm:rounded-none max-sm:p-4 sm:max-w-lg'
      contentHeight='min(48vh, 460px)'
      footerClassName='grid grid-cols-2 gap-2 sm:flex'
      footer={
        <>
          <Button onClick={handleReset} variant='outline' type='button'>
            <RotateCcw className='mr-2 h-4 w-4' />
            {t('Reset')}
          </Button>
          <Button disabled={invalid} onClick={handleApply} type='button'>
            <Search className='mr-2 h-4 w-4' />
            {t('Apply Filters')}
          </Button>
        </>
      }
    >
      <ScrollArea className='h-full pr-3 sm:pr-4'>
        <div className='grid gap-2.5 py-2'>
          {/* Quick time range selection */}
          <div className='grid gap-2'>
            <Label className='flex items-center gap-2'>
              <Calendar className='h-4 w-4' />
              {t('Quick Range')}
            </Label>
            <div className='grid grid-cols-2 gap-2 sm:flex'>
              {TIME_RANGE_PRESETS.map((range) => (
                <Button
                  key={range.days}
                  type='button'
                  size='sm'
                  variant={selectedRange === range.days ? 'default' : 'outline'}
                  onClick={() => handleQuickRange(range.days)}
                  className={cn(
                    'flex-1',
                    selectedRange === range.days &&
                      'ring-ring ring-2 ring-offset-2'
                  )}
                >
                  {t(range.label)}
                </Button>
              ))}
            </div>
          </div>

          <SectionDivider label={t('Custom Time Range')} />

          {/* Custom time range */}
          <div className='grid gap-2.5'>
            <div className='grid gap-2'>
              <Label htmlFor='start_timestamp'>{t('Start Time')}</Label>
              <DateTimePicker
                value={start}
                onChange={(date) => change('start_date', date)}
                placeholder={t('Select start time')}
              />
            </div>

            <div className='grid gap-2'>
              <Label htmlFor='end_timestamp'>{t('End Time')}</Label>
              <DateTimePicker
                value={end}
                onChange={(date) => change('end_date', date)}
                placeholder={t('Select end time')}
              />
            </div>
          </div>

          {invalid && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Start Time')} ≤ {t('End Time')}
            </p>
          )}
          <SectionDivider label={t('Status')} />
          <Select
            items={options}
            value={draft.status || 'all'}
            onValueChange={(v) =>
              setDraft({ ...draft, status: v === 'all' ? '' : (v ?? '') })
            }
          >
            <SelectTrigger aria-label={t('Status')} className='w-full'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {options.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
      </ScrollArea>
    </Dialog>
  )
}
