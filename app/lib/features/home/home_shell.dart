import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/family/family_page.dart';
import 'package:dear_baby/features/growth/growth_center_page.dart';
import 'package:dear_baby/features/home/home_page.dart';

class HomeShell extends StatefulWidget {
  const HomeShell({super.key});

  @override
  State<HomeShell> createState() => _HomeShellState();
}

class _HomeShellState extends State<HomeShell> {
  // Default landing tab is 宝宝养成, matching the V1.2.1 design contract.
  int _index = 1;
  // Build other tabs on first visit so their network loads do not compete with
  // the home screen at launch.
  final Set<int> _visited = {1};

  @override
  void initState() {
    super.initState();
    homeShellTabRequest.addListener(_onTabRequest);
  }

  @override
  void dispose() {
    homeShellTabRequest.removeListener(_onTabRequest);
    super.dispose();
  }

  void _onTabRequest() {
    final requested = homeShellTabRequest.value;
    if (requested < 0) return;
    homeShellTabRequest.value = -1;
    if (!mounted) return;
    setState(() {
      _index = requested;
      _visited.add(requested);
    });
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    StoreProvider.of(context);
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        FocusManager.instance.primaryFocus?.unfocus();
        if (_index != 1) {
          setState(() => _index = 1);
        } else {
          SystemNavigator.pop();
        }
      },
      child: Scaffold(
      body: Column(
        children: [
          Expanded(
            child: IndexedStack(
              index: _index,
              children: [
                _visited.contains(0)
                    ? const GrowthCenterPage()
                    : const SizedBox.shrink(),
                _visited.contains(1)
                    ? const HomePage()
                    : const SizedBox.shrink(),
                _visited.contains(2)
                    ? const FamilyPage()
                    : const SizedBox.shrink(),
              ],
            ),
          ),
          Container(
            margin: const EdgeInsets.fromLTRB(14, 0, 14, 8),
            padding: const EdgeInsets.all(5),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(22),
              boxShadow: [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 18,
                  offset: const Offset(0, 6),
                ),
              ],
            ),
            child: SafeArea(
              top: false,
              child: Row(
                children: [
                  _tab(
                    palette,
                    index: 0,
                    icon: Icons.auto_awesome_rounded,
                    label: '成长中心',
                  ),
                  _tab(
                    palette,
                    index: 1,
                    icon: Icons.home_rounded,
                    label: '宝宝养成',
                  ),
                  _tab(
                    palette,
                    index: 2,
                    icon: Icons.family_restroom_rounded,
                    label: '我的家',
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
      ),
    );
  }

  Widget _tab(
    AppPalette palette, {
    required int index,
    required IconData icon,
    required String label,
  }) {
    final active = _index == index;
    return Expanded(
      child: GestureDetector(
        onTap: () {
          FocusManager.instance.primaryFocus?.unfocus();
          setState(() {
            _index = index;
            _visited.add(index);
          });
        },
        behavior: HitTestBehavior.opaque,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 180),
          height: 52,
          decoration: BoxDecoration(
            color: active ? palette.coralSoft : Colors.transparent,
            borderRadius: BorderRadius.circular(17),
          ),
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(
                icon,
                size: 21,
                color: active ? palette.coralInk : palette.muted2,
              ),
              const SizedBox(height: 2),
              Text(
                label,
                style: TextStyle(
                  fontSize: 11.5,
                  fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                  color: active ? palette.coralInk : palette.muted2,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
