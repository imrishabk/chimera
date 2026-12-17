import grpc


class AbortError(Exception):
    """Raised by the fake context when a handler aborts the RPC."""


class FakeContext:
    def __init__(self, metadata: tuple[tuple[str, str], ...] = ()) -> None:
        self._metadata = list(metadata)
        self._code = None
        self.details = None
        self.aborted = None

    def invocation_metadata(self):
        return self._metadata

    async def abort(self, code, details=""):
        self.aborted = (code, details)
        raise AbortError(details)

    def set_code(self, code):
        self._code = code

    def set_details(self, details):
        self.details = details

    def code(self):
        return self._code


def ok_context(**kwargs) -> FakeContext:
    context = FakeContext(**kwargs)
    context.set_code(grpc.StatusCode.OK)
    return context
