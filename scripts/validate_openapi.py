#!/usr/bin/env python3
"""dear-baby OpenAPI 契约校验。

用法: python3 scripts/validate_openapi.py [api/openapi.yaml]

检查项：
  1. YAML 可解析且无重复 key
  2. 所有内部 $ref 可解析
  3. operationId 存在、唯一、命名合法
  4. 路径参数均已声明
  5. 每个 operation 有 tags/summary/responses
  6. 受保护接口声明 401/403；带路径参数声明 404；写操作声明 429
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

import yaml
from yaml.constructor import ConstructorError


class UniqueKeyLoader(yaml.SafeLoader):
    pass


def _construct_mapping(loader, node, deep=False):
    mapping = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=deep)
        if key in mapping:
            raise ConstructorError(
                "while constructing a mapping",
                node.start_mark,
                f"found duplicate key {key!r}",
                key_node.start_mark,
            )
        mapping[key] = loader.construct_object(value_node, deep=deep)
    return mapping


UniqueKeyLoader.add_constructor(
    yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, _construct_mapping
)

METHODS = {"get", "post", "put", "patch", "delete", "head"}
ID_RE = re.compile(r"^[A-Za-z][A-Za-z0-9]*$")


def collect_refs(obj):
    if isinstance(obj, dict):
        for key, value in obj.items():
            if key == "$ref" and isinstance(value, str):
                yield value
            else:
                yield from collect_refs(value)
    elif isinstance(obj, list):
        for value in obj:
            yield from collect_refs(value)


def resolve(doc, ref):
    if not ref.startswith("#/"):
        raise ValueError(f"external ref not checked: {ref}")
    cur = doc
    for part in ref[2:].split("/"):
        cur = cur[part.replace("~1", "/").replace("~0", "~")]
    return cur


def resolve_param(doc, param):
    if isinstance(param, dict) and "$ref" in param:
        return resolve(doc, param["$ref"])
    return param


def main() -> int:
    path = Path(sys.argv[1] if len(sys.argv) > 1 else "api/openapi.yaml")
    try:
        doc = yaml.load(path.read_text(encoding="utf-8"), Loader=UniqueKeyLoader)
    except Exception as exc:  # noqa: BLE001
        print(f"YAML parse failed: {exc}")
        return 1

    errors: list[str] = []
    if not str(doc.get("openapi", "")).startswith("3.0"):
        errors.append("openapi version must be 3.0.x")

    for ref in collect_refs(doc):
        try:
            resolve(doc, ref)
        except Exception as exc:  # noqa: BLE001
            errors.append(f"unresolved $ref {ref}: {exc}")

    params_comp = doc.get("components", {}).get("parameters", {})
    op_ids: dict[str, str] = {}
    op_count = 0
    for route, item in doc.get("paths", {}).items():
        if not route.startswith("/"):
            errors.append(f"path must start with /: {route}")
            continue
        route_params = {
            name for name in re.findall(r"\{([^}]+)\}", route)
        }
        path_level = [resolve_param(doc, p) for p in item.get("parameters", [])]
        for method, op in item.items():
            if method not in METHODS:
                continue
            op_count += 1
            label = f"{method.upper()} {route}"
            oid = op.get("operationId")
            if not oid:
                errors.append(f"{label}: missing operationId")
            elif not ID_RE.match(oid):
                errors.append(f"{label}: invalid operationId {oid!r}")
            elif oid in op_ids:
                errors.append(f"{label}: duplicate operationId {oid!r} (also {op_ids[oid]})")
            else:
                op_ids[oid] = label

            if not op.get("tags"):
                errors.append(f"{label}: missing tags")
            if not op.get("summary"):
                errors.append(f"{label}: missing summary")

            responses = op.get("responses") or {}
            if not responses:
                errors.append(f"{label}: missing responses")
            public = op.get("security") == []
            params = path_level + [resolve_param(doc, p) for p in op.get("parameters", [])]
            declared = {
                p.get("name") for p in params if p.get("in") == "path"
            }
            missing_params = route_params - declared
            if missing_params:
                errors.append(f"{label}: undeclared path params {sorted(missing_params)}")

            if not public:
                for code in ("401", "403"):
                    if code not in responses:
                        errors.append(f"{label}: missing {code}")
            if route_params and "404" not in responses:
                errors.append(f"{label}: missing 404")
            if method in {"post", "put", "patch", "delete"} and "429" not in responses:
                errors.append(f"{label}: missing 429")

    if errors:
        print(f"OpenAPI validation failed ({len(errors)} issues):")
        for err in errors:
            print(f"  - {err}")
        return 1

    print(
        f"OpenAPI OK: {len(doc.get('paths', {}))} paths, {op_count} operations, "
        f"{len(op_ids)} unique operationIds, {len(doc.get('components', {}).get('schemas', {}))} schemas"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
