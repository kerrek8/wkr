type MeasurementFields = { raw_display_value?: string | null; numeric_value?: number | null; text_value?: string | null; boolean_value?: boolean | null };
type FormattedMeasurement = MeasurementFields & { value_qualifier?: string | null; uncertainty_value?: number | null };

export function measurementValue(value: MeasurementFields): string | number {
  return value.raw_display_value || (value.numeric_value ?? (value.text_value || (value.boolean_value == null ? '—' : value.boolean_value ? 'да' : 'нет')));
}

export function formatMeasurement(value: FormattedMeasurement): string {
  const raw = value.raw_display_value;
  const hasStructuredValue = value.numeric_value != null || value.text_value != null || value.boolean_value != null;
  if (!hasStructuredValue) return raw ? `Исходная запись: ${raw}` : '—';

  const structuredValue = value.value_qualifier === 'not_detected'
    ? 'не обнаружено'
    : `${value.value_qualifier === 'less_than' ? '< ' : value.value_qualifier === 'greater_than' ? '> ' : ''}${measurementValue({ numeric_value: value.numeric_value, text_value: value.text_value, boolean_value: value.boolean_value })}`;
  const withUncertainty = value.uncertainty_value == null ? structuredValue : `${structuredValue} ± ${value.uncertainty_value}`;
  return raw ? `Исходная запись: ${raw}; Значение: ${withUncertainty}` : withUncertainty;
}
