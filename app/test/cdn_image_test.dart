import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/utils/cdn_image.dart';

void main() {
  group('CdnImage.thumb', () {
    test('adds an ESA resize and quality operation', () {
      expect(
        CdnImage.thumb('https://cdn.example.com/a/photo.jpg', width: 200),
        'https://cdn.example.com/a/photo.jpg'
        '?image_process=resize,w_200/quality,Q_80',
      );
    });

    test('appends to an existing query string', () {
      expect(
        CdnImage.thumb(
          'https://cdn.example.com/a/photo.webp?token=abc',
          width: 160,
          quality: 75,
        ),
        'https://cdn.example.com/a/photo.webp?token=abc'
        '&image_process=resize,w_160/quality,Q_75',
      );
    });

    test('keeps the fragment at the end', () {
      expect(
        CdnImage.thumb('https://cdn.example.com/a.png#preview', width: 64),
        'https://cdn.example.com/a.png'
        '?image_process=resize,w_64/quality,Q_80#preview',
      );
    });

    test('does not double-process a URL', () {
      const url = 'https://cdn.example.com/a.jpg?image_process=format,png';
      expect(CdnImage.thumb(url, width: 200), url);
    });

    test('leaves videos, PDFs and local files untouched', () {
      for (final url in const [
        'https://cdn.example.com/a.mp4',
        'https://cdn.example.com/a.pdf',
        'file:///tmp/a.jpg',
        'data:image/png;base64,abc',
        '/relative/a.jpg',
      ]) {
        expect(CdnImage.thumb(url, width: 200), url);
      }
    });

    test('rounds quality to a multiple of five and clamps width', () {
      expect(
        CdnImage.thumb('https://cdn.example.com/a.jpg',
            width: 99999, quality: 83),
        'https://cdn.example.com/a.jpg'
        '?image_process=resize,w_2048/quality,Q_85',
      );
    });
  });
}
