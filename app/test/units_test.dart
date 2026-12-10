import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('volume conversion', () {
    test('ml to oz and back preserve the value', () {
      const ml = 120.0;
      final oz = mlToOz(ml);
      expect(oz, closeTo(4.057, 0.001));
      expect(ozToMl(oz), closeTo(ml, 0.0001));
    });

    test('formatVolume honours the preferred unit', () {
      expect(formatVolume(120, VolumeUnit.ml), '120ml');
      expect(formatVolume(120, VolumeUnit.oz), '4.1oz');
      expect(formatVolume(29.5735295625, VolumeUnit.oz), '1oz');
    });

    test('bottle snapping follows 10ml and 0.5oz steps', () {
      expect(snapBottleAmount(123, VolumeUnit.ml), 120);
      expect(snapBottleAmount(126, VolumeUnit.ml), 130);
      expect(snapBottleAmount(3.3, VolumeUnit.oz), 3.5);
      expect(bottleStep(VolumeUnit.ml), 5);
      expect(bottleStep(VolumeUnit.oz), 0.2);
    });
  });

  group('temperature conversion', () {
    test('Celsius and Fahrenheit round trip', () {
      expect(celsiusToFahrenheit(37), closeTo(98.6, 0.001));
      expect(fahrenheitToCelsius(98.6), closeTo(37, 0.001));
    });

    test('formatTemperature honours the preferred unit', () {
      expect(formatTemperature(37.3, TemperatureUnit.celsius), '37.3℃');
      expect(formatTemperature(37.3, TemperatureUnit.fahrenheit), '99.1℉');
    });

    test('input conversion for imperial input', () {
      expect(inputToMl(4.0, VolumeUnit.oz), closeTo(118.294, 0.01));
      expect(mlToInput(118.294, VolumeUnit.oz), closeTo(4, 0.001));
      expect(inputToCelsius(98.6, TemperatureUnit.fahrenheit),
          closeTo(37, 0.001));
    });
  });
}
