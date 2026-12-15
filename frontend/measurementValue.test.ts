import { expect, test } from 'bun:test';
import { formatMeasurement, measurementValue } from './src/measurementValue';

test('measurement output preserves zero, false and missing values', () => {
  expect(measurementValue({ numeric_value: 0 })).toBe(0);
  expect(measurementValue({ boolean_value: false })).toBe('нет');
  expect(measurementValue({})).toBe('—');
  expect(measurementValue({ raw_display_value: 'менее 1', numeric_value: 0 })).toBe('менее 1');
});

test('formatted measurements preserve typed values, qualifiers and uncertainty', () => {
  expect(formatMeasurement({ numeric_value: 0, value_qualifier: 'exact' })).toBe('0');
  expect(formatMeasurement({ boolean_value: false, value_qualifier: 'exact' })).toBe('нет');
  expect(formatMeasurement({ text_value: 'trace', value_qualifier: 'exact' })).toBe('trace');
  expect(formatMeasurement({ boolean_value: true, value_qualifier: 'exact' })).toBe('да');
  expect(formatMeasurement({ numeric_value: 1, value_qualifier: 'less_than' })).toBe('< 1');
  expect(formatMeasurement({ numeric_value: 1, value_qualifier: 'greater_than' })).toBe('> 1');
  expect(formatMeasurement({ numeric_value: 0, uncertainty_value: 0, value_qualifier: 'exact' })).toBe('0 ± 0');
  expect(formatMeasurement({ value_qualifier: 'not_detected' })).toBe('—');
  expect(formatMeasurement({ numeric_value: 1, value_qualifier: 'not_detected' })).toBe('не обнаружено');
});

test('raw display and structured measurements remain distinct', () => {
  expect(formatMeasurement({ raw_display_value: '< 1' })).toBe('Исходная запись: < 1');
  expect(formatMeasurement({ raw_display_value: '< 1', numeric_value: 1, value_qualifier: 'less_than' })).toBe('Исходная запись: < 1; Значение: < 1');
});
