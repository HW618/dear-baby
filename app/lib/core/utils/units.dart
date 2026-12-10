import 'package:dear_baby/core/models/models.dart';

/// The API transports millilitres and Celsius only; local preferences are
/// converted at the UI boundary. Keep all rounding rules in one place so tests
/// and widgets agree.
const double millilitresPerOunce = 29.5735295625;

double mlToOz(double ml) => ml / millilitresPerOunce;

double ozToMl(double oz) => oz * millilitresPerOunce;

double celsiusToFahrenheit(double celsius) => celsius * 9 / 5 + 32;

double fahrenheitToCelsius(double fahrenheit) => (fahrenheit - 32) * 5 / 9;

String formatVolume(double ml, VolumeUnit unit) {
  if (unit == VolumeUnit.oz) {
    final oz = mlToOz(ml);
    final text = oz.toStringAsFixed(1);
    return '${text.endsWith('.0') ? text.substring(0, text.length - 2) : text}oz';
  }
  final rounded = ml.round();
  return '${rounded}ml';
}

String formatTemperature(double celsius, TemperatureUnit unit) {
  if (unit == TemperatureUnit.fahrenheit) {
    final value = celsiusToFahrenheit(celsius);
    final text = value.toStringAsFixed(1);
    return '${text.endsWith('.0') ? text.substring(0, text.length - 2) : text}℉';
  }
  final text = celsius.toStringAsFixed(1);
  return '${text.endsWith('.0') ? text.substring(0, text.length - 2) : text}℃';
}

/// Converts an amount typed by the user in their preferred unit back to ml.
double inputToMl(double value, VolumeUnit unit) =>
    unit == VolumeUnit.oz ? ozToMl(value) : value;

/// Converts ml to the value shown in an editable amount field.
double mlToInput(double ml, VolumeUnit unit) =>
    unit == VolumeUnit.oz ? mlToOz(ml) : ml;

double inputToCelsius(double value, TemperatureUnit unit) =>
    unit == TemperatureUnit.fahrenheit ? fahrenheitToCelsius(value) : value;

double celsiusToInput(double celsius, TemperatureUnit unit) =>
    unit == TemperatureUnit.fahrenheit ? celsiusToFahrenheit(celsius) : celsius;

/// Bottle drag snapping: 10 ml normally, 0.5 oz in imperial mode.
double snapBottleAmount(double raw, VolumeUnit unit) {
  if (unit == VolumeUnit.oz) {
    return (raw * 2).round() / 2;
  }
  return (raw / 10).round() * 10;
}

/// +/- button step: 5 ml normally, 0.2 oz in imperial mode.
double bottleStep(VolumeUnit unit) => unit == VolumeUnit.oz ? 0.2 : 5;

double bottleMax(VolumeUnit unit) => unit == VolumeUnit.oz ? 8.0 : 240;

double kgToJin(double kg) => kg * 2;

double jinToKg(double jin) => jin / 2;

double weightInputToKg(double value, GrowthWeightUnit unit) =>
    unit == GrowthWeightUnit.jin ? jinToKg(value) : value;

double kgToWeightInput(double kg, GrowthWeightUnit unit) =>
    unit == GrowthWeightUnit.jin ? kgToJin(kg) : kg;

String formatGrowthWeight(double kg, GrowthWeightUnit unit) {
  final val = kgToWeightInput(kg, unit);
  return '${val.toStringAsFixed(2)}${unit == GrowthWeightUnit.jin ? '斤' : 'kg'}';
}
