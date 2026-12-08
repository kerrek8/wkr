import { expect, test } from 'bun:test';
import { measurementValue } from './src/measurementValue';

test('measurement output preserves zero, false and missing values', () => {
  expect(measurementValue({ numeric_value: 0 })).toBe(0);
  expect(measurementValue({ boolean_value: false })).toBe('нет');
  expect(measurementValue({})).toBe('—');
  expect(measurementValue({ raw_display_value: 'менее 1', numeric_value: 0 })).toBe('менее 1');
});
