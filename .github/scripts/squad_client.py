"""Run one isolated MCP client against the synthetic Go stdio test peer."""

import asyncio
import sys
from importlib.metadata import version

from mcp import ClientSession, StdioServerParameters, stdio_client


async def check():
    peer = StdioServerParameters(
        command=sys.argv[1],
        args=["-test.run=^TestStdioPeer$"],
        env={"SQUAD_STDIO_FIXTURE": "1"},
    )
    async with stdio_client(peer) as streams, ClientSession(*streams) as session:
        hello = await session.initialize()
        wire = hello.model_dump(by_alias=True)["protocolVersion"]
        assert hello.capabilities.tools is not None
        print(f"mcp={version('mcp')} protocol={wire} tools=true")
        tools = (await session.list_tools()).tools
        name = "readSquadTaskStatus"
        assert [tool.name for tool in tools] == [name]
        args = {"source_task_id": "00000000-0000-4000-8000-000000000001"}
        result = await session.call_tool(name, args)
        assert result.model_dump(by_alias=True)["structuredContent"]["status"] == "queued"
        args["source_task_id"] = "00000000-0000-4000-8000-000000000002"
        denied = await session.call_tool(name, args)
        assert denied.model_dump(by_alias=True)["isError"]
        assert denied.content[0].text == "squad_task_unavailable"


if __name__ == "__main__":
    asyncio.run(asyncio.wait_for(check(), timeout=25))
