"""gRPC health service backed by a real database probe."""

from __future__ import annotations

import grpc
from grpc_health.v1 import health_pb2, health_pb2_grpc

from app.services.db import db_healthy

SERVICE_NAME = "ai_core.v1.AIService"


class DatabaseHealthServicer(health_pb2_grpc.HealthServicer):
    """``grpc_health_v1`` implementation reporting SERVING/NOT_SERVING."""

    async def Check(self, request, context):
        if request.service not in ("", SERVICE_NAME):
            await context.abort(grpc.StatusCode.NOT_FOUND, "unknown service")
        healthy = await db_healthy()
        return health_pb2.HealthCheckResponse(
            status=health_pb2.HealthCheckResponse.SERVING
            if healthy
            else health_pb2.HealthCheckResponse.NOT_SERVING
        )

    async def Watch(self, request, context):
        # A minimal one-shot watch: report the current state once. Full
        # streaming health updates are not required for probes.
        response = await self.Check(request, context)
        yield response
