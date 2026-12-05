"""Translate the version-pinned Sherpa C configuration structs for Win64."""

import pathlib
import re
import sys

header = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
header = re.sub(r"/\*.*?\*/|//[^\n]*", "", header, flags=re.S)
structs = dict(re.findall(r"typedef\s+struct\s+(\w+)\s*\{([^{}]*)\}\s*\1\s*;", header))
types = {
    "int32_t": "int32", "int64_t": "int64", "float": "float32",
    "double": "float64", "const char *": "*byte", "const void *": "uintptr",
}
generated = {}


def emit(name):
    if name in generated:
        return
    fields = []
    for declaration in structs[name].split(";"):
        declaration = " ".join(declaration.split())
        if not declaration:
            continue
        match = re.fullmatch(r"(.+?)(\w+)(?:\[(\d+)\])?", declaration)
        if match is None:
            raise ValueError(declaration)
        c_type, field, array = match.groups()
        c_type = c_type.strip()
        if c_type in structs:
            emit(c_type)
            go_type = c_type
        else:
            go_type = types[c_type]
        if array:
            go_type = f"[{array}]{go_type}"
        fields.append(f"\t{field} {go_type}\n")
    generated[name] = f"type {name} struct {{\n{''.join(fields)}}}\n"


emit("SherpaOnnxOfflineRecognizerConfig")
output = "// Code generated from sherpa-onnx v2.0.3 c-api.h. DO NOT EDIT.\n\npackage main\n\n"
pathlib.Path(sys.argv[2]).write_text(output + "\n".join(generated.values()), encoding="utf-8")
