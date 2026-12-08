export function measurementValue(value: { raw_display_value?: string | null; numeric_value?: number | null; text_value?: string | null; boolean_value?: boolean | null }): string | number {
  return value.raw_display_value || (value.numeric_value ?? (value.text_value || (value.boolean_value == null ? '—' : value.boolean_value ? 'да' : 'нет')));
}
