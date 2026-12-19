"""Generated gRPC stubs.

``grpc_tools.protoc`` emits absolute imports (``from ai_core.v1 import ...``)
rooted at the proto include path, so the generated directory must be
importable as a top-level package root. Add it here so every entry point
(``python -m app.main``, Docker, pytest) works without extra PYTHONPATH.
"""

import sys
from pathlib import Path

_GENERATED = str(Path(__file__).resolve().parent / "generated")
if _GENERATED not in sys.path:
    sys.path.append(_GENERATED)

from ai_core.v1 import ai_core_pb2, ai_core_pb2_grpc  # noqa: E402

__all__ = ["ai_core_pb2", "ai_core_pb2_grpc"]
