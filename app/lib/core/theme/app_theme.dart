import 'package:flutter/material.dart';

@immutable
class AppPalette extends ThemeExtension<AppPalette> {
  const AppPalette({
    required this.bg,
    required this.bgDeep,
    required this.card,
    required this.cardSoft,
    required this.ink,
    required this.inkSoft,
    required this.muted,
    required this.muted2,
    required this.coral,
    required this.coralDeep,
    required this.coralInk,
    required this.coralSoft,
    required this.onCoral,
    required this.sage,
    required this.sageSoft,
    required this.sageInk,
    required this.amber,
    required this.amberSoft,
    required this.amberInk,
    required this.blue,
    required this.blueSoft,
    required this.blueInk,
    required this.danger,
    required this.dangerSoft,
    required this.line,
    required this.lineStrong,
    required this.shadow,
  });

  final Color bg;
  final Color bgDeep;
  final Color card;
  final Color cardSoft;
  final Color ink;
  final Color inkSoft;
  final Color muted;
  final Color muted2;
  final Color coral;
  final Color coralDeep;
  final Color coralInk;
  final Color coralSoft;
  final Color onCoral;
  final Color sage;
  final Color sageSoft;
  final Color sageInk;
  final Color amber;
  final Color amberSoft;
  final Color amberInk;
  final Color blue;
  final Color blueSoft;
  final Color blueInk;
  final Color danger;
  final Color dangerSoft;
  final Color line;
  final Color lineStrong;
  final Color shadow;

  static const light = AppPalette(
    bg: Color(0xFFFFF9F2),
    bgDeep: Color(0xFFFDF4E8),
    card: Color(0xFFFFFFFF),
    cardSoft: Color(0xFFFFFBF6),
    ink: Color(0xFF3E2C23),
    inkSoft: Color(0xFF5A4437),
    muted: Color(0xFF8A7566),
    muted2: Color(0xFFB09A89),
    coral: Color(0xFFE9895B),
    coralDeep: Color(0xFFD97745),
    coralInk: Color(0xFFB85E33),
    coralSoft: Color(0xFFFBE8DD),
    onCoral: Color(0xFFFFFFFF),
    sage: Color(0xFF9CB380),
    sageSoft: Color(0xFFEDF2E5),
    sageInk: Color(0xFF5F7546),
    amber: Color(0xFFF6C667),
    amberSoft: Color(0xFFFCF2D9),
    amberInk: Color(0xFF8A6418),
    blue: Color(0xFFA9C4D4),
    blueSoft: Color(0xFFEAF2F6),
    blueInk: Color(0xFF4F7185),
    danger: Color(0xFFB94A3B),
    dangerSoft: Color(0xFFF9E4DF),
    line: Color(0x173E2C23),
    lineStrong: Color(0x293E2C23),
    shadow: Color(0x175C3E28),
  );

  static const dark = AppPalette(
    bg: Color(0xFF211A16),
    bgDeep: Color(0xFF2A211C),
    card: Color(0xFF2C231E),
    cardSoft: Color(0xFF332821),
    ink: Color(0xFFF8EEE4),
    inkSoft: Color(0xFFE7D6C7),
    muted: Color(0xFFB9A18D),
    muted2: Color(0xFF8E7866),
    coral: Color(0xFFF09A6B),
    coralDeep: Color(0xFFE9895B),
    coralInk: Color(0xFFF3A77E),
    coralSoft: Color(0x2EE9895B),
    onCoral: Color(0xFF2B1A12),
    sage: Color(0xFFA8C08C),
    sageSoft: Color(0x289CB380),
    sageInk: Color(0xFFBCD3A1),
    amber: Color(0xFFF6C667),
    amberSoft: Color(0x24F6C667),
    amberInk: Color(0xFFF3D58C),
    blue: Color(0xFFA9C4D4),
    blueSoft: Color(0x26A9C4D4),
    blueInk: Color(0xFFBFD8E4),
    danger: Color(0xFFF08A78),
    dangerSoft: Color(0x38B94A3B),
    line: Color(0x17FFF1E4),
    lineStrong: Color(0x29FFF1E4),
    shadow: Color(0x47000000),
  );

  static AppPalette of(BuildContext context) =>
      Theme.of(context).extension<AppPalette>() ?? light;

  @override
  AppPalette copyWith() => this;

  @override
  AppPalette lerp(ThemeExtension<AppPalette>? other, double t) {
    if (other is! AppPalette) return this;
    Color blend(Color a, Color b) => Color.lerp(a, b, t) ?? a;
    return AppPalette(
      bg: blend(bg, other.bg),
      bgDeep: blend(bgDeep, other.bgDeep),
      card: blend(card, other.card),
      cardSoft: blend(cardSoft, other.cardSoft),
      ink: blend(ink, other.ink),
      inkSoft: blend(inkSoft, other.inkSoft),
      muted: blend(muted, other.muted),
      muted2: blend(muted2, other.muted2),
      coral: blend(coral, other.coral),
      coralDeep: blend(coralDeep, other.coralDeep),
      coralInk: blend(coralInk, other.coralInk),
      coralSoft: blend(coralSoft, other.coralSoft),
      onCoral: blend(onCoral, other.onCoral),
      sage: blend(sage, other.sage),
      sageSoft: blend(sageSoft, other.sageSoft),
      sageInk: blend(sageInk, other.sageInk),
      amber: blend(amber, other.amber),
      amberSoft: blend(amberSoft, other.amberSoft),
      amberInk: blend(amberInk, other.amberInk),
      blue: blend(blue, other.blue),
      blueSoft: blend(blueSoft, other.blueSoft),
      blueInk: blend(blueInk, other.blueInk),
      danger: blend(danger, other.danger),
      dangerSoft: blend(dangerSoft, other.dangerSoft),
      line: blend(line, other.line),
      lineStrong: blend(lineStrong, other.lineStrong),
      shadow: blend(shadow, other.shadow),
    );
  }
}

ThemeData buildAppTheme(AppPalette palette, {required Brightness brightness}) {
  final base = ThemeData(
    useMaterial3: true,
    brightness: brightness,
    scaffoldBackgroundColor: palette.bg,
    extensions: [palette],
    colorScheme: ColorScheme.fromSeed(
      seedColor: palette.coral,
      brightness: brightness,
      surface: palette.card,
    ).copyWith(
      primary: palette.coral,
      onPrimary: palette.onCoral,
      secondary: palette.sage,
      error: palette.danger,
      onSurface: palette.ink,
      surface: palette.card,
      outline: palette.lineStrong,
    ),
  );

  final textTheme = base.textTheme
      .apply(bodyColor: palette.ink, displayColor: palette.ink)
      .copyWith(
        titleLarge: TextStyle(
          fontSize: 22,
          fontWeight: FontWeight.w700,
          color: palette.ink,
          height: 1.3,
        ),
        titleMedium: TextStyle(
          fontSize: 17,
          fontWeight: FontWeight.w700,
          color: palette.ink,
          height: 1.35,
        ),
        bodyLarge: TextStyle(fontSize: 15, color: palette.ink, height: 1.55),
        bodyMedium: TextStyle(fontSize: 14, color: palette.inkSoft, height: 1.55),
        bodySmall: TextStyle(fontSize: 12, color: palette.muted, height: 1.45),
      );

  return base.copyWith(
    textTheme: textTheme,
    // Avoid InkSparkle's complex fragment shader which can trigger Impeller
    // rendering artifacts on some iOS devices.
    splashFactory: InkRipple.splashFactory,
    appBarTheme: AppBarTheme(
      backgroundColor: Colors.transparent,
      surfaceTintColor: Colors.transparent,
      foregroundColor: palette.ink,
      elevation: 0,
      centerTitle: false,
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: palette.coral,
        foregroundColor: palette.onCoral,
        minimumSize: const Size(64, 52),
        padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 14),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(18)),
        textStyle: const TextStyle(fontSize: 15.5, fontWeight: FontWeight.w700),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: palette.ink,
        minimumSize: const Size(64, 48),
        side: BorderSide(color: palette.lineStrong),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
        textStyle: const TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        foregroundColor: palette.coralInk,
        minimumSize: const Size(48, 44),
        textStyle: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
      ),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: palette.cardSoft,
      hintStyle: TextStyle(color: palette.muted2, fontSize: 14.5),
      labelStyle: TextStyle(color: palette.muted, fontSize: 13.5),
      contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 15),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide(color: palette.line),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide(color: palette.line),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide(color: palette.coral, width: 1.6),
      ),
    ),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: brightness == Brightness.dark
          ? palette.cardSoft
          : const Color(0xFF3E2C23),
      contentTextStyle: TextStyle(
        color: brightness == Brightness.dark ? palette.ink : Colors.white,
        fontSize: 14,
      ),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
      insetPadding: const EdgeInsets.fromLTRB(20, 0, 20, 18),
    ),
    dividerTheme: DividerThemeData(color: palette.line, thickness: 1, space: 1),
    switchTheme: SwitchThemeData(
      trackColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected)
            ? palette.coral
            : palette.lineStrong,
      ),
      thumbColor: const WidgetStatePropertyAll(Colors.white),
      trackOutlineColor: const WidgetStatePropertyAll(Colors.transparent),
    ),
    bottomSheetTheme: const BottomSheetThemeData(
      backgroundColor: Colors.transparent,
      surfaceTintColor: Colors.transparent,
      modalBackgroundColor: Colors.transparent,
      shadowColor: Colors.transparent,
      elevation: 0,
      modalElevation: 0,
      showDragHandle: false,
    ),
    progressIndicatorTheme: ProgressIndicatorThemeData(color: palette.coral),
  );
}
