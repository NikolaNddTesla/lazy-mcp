// Optional interop test. The fixture must have the TypeScript SDK installed.
// Choose an idempotent no-argument tool. It is invoked both directly and via lazy-mcp.
import {createRequire} from "node:module";
import {mkdtemp,writeFile,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {resolve,dirname,join,basename} from "node:path";
import assert from "node:assert/strict";
import {fileURLToPath} from "node:url";

const [entry, name] = process.argv.slice(2);
if (!entry || !name) throw Error("Usage: node scripts/interop.mjs /path/to/node/server.js read_only_tool");
const target=resolve(entry);
const require=createRequire(target);
const {Client}=require("@modelcontextprotocol/sdk/client/index.js");
const {StdioClientTransport}=require("@modelcontextprotocol/sdk/client/stdio.js");
const root=resolve(dirname(fileURLToPath(import.meta.url)),"..");
const binary=join(root,"bin",process.platform==="win32"?"lazy-mcp.exe":"lazy-mcp");
const temp=await mkdtemp(join(tmpdir(),"lazy-interop-"));
const path=join(temp,"config.json");
const direct={command:process.execPath,args:[target]};
const gateway={command:binary,args:["serve","--config",path],env:{LAZY_MCP_CACHE:join(temp,"index")}};
const client=async (config,run)=>{
    const c=new Client({name:"interop",version:"1"});
    try {
        await c.connect(new StdioClientTransport(config));
        return await run(c);
    } finally { await c.close(); }
};
const bytes=v=>Buffer.byteLength(JSON.stringify(v),"utf8");
try {
    await writeFile(path,JSON.stringify({mcpServers:{sample:direct,unused:{command:binary,args:["demo"]}}}));
    const {tools,answer}=await client(direct,async c=>{
        const {tools}=await c.listTools();
        assert(tools.some(t=>t.name===name));
        const answer=await c.callTool({name,arguments:{}});
        assert(!answer.isError);
        return {tools,answer};
    });
    const find=async(c,args={})=>{
        const r=await c.callTool({name:"lazy_find",arguments:args});
        assert(!r.isError,JSON.stringify(r));
        return r.structuredContent;
    };
    const exposed=await client(gateway,async c=>{
        const list=(await c.listTools()).tools;
        assert.deepEqual(list.map(t=>t.name).sort(),["lazy_call","lazy_find"]);
        const inv=await find(c);
        assert.equal(inv.unindexed,2);
        assert(inv.matches.every(m=>m.service.state==="cold"&&!m.service.starts));
        assert.equal((await find(c,{server:"sample",limit:30})).total,tools.length);
        const selected=await find(c,{query:"sample/"+name});
        assert.deepEqual(selected.definition.inputSchema,tools.find(t=>t.name===name).inputSchema);
        const via=await c.callTool({name:"lazy_call",arguments:{id:"sample/"+name,arguments:{}}});
        assert.deepEqual(via.content,answer.content);
        assert.deepEqual(via.structuredContent,answer.structuredContent);
        assert.deepEqual((await c.listTools()).tools,list);
        const after=await find(c);
        assert.equal(after.matches[0].service.starts,1);
        assert.equal(after.matches[1].service.state,"cold");
        return list;
    });
    await client(gateway,async c=>{
        const cached=await find(c,{query:name});
        assert.equal(cached.matches[0].id,"sample/"+name);
        const s=(await find(c)).matches[0].service;
        assert.equal(s.state,"indexed");
        assert.equal(s.starts??0,0);
    });
    console.log(JSON.stringify({passed:true,tool:name,directTools:tools.length,exposedTools:exposed.length,
        directToolListBytes:bytes(tools),gatewayToolListBytes:bytes(exposed),cachedSearchStarts:0},null,2));
} finally {
    if (dirname(temp)===resolve(tmpdir()) && basename(temp).startsWith("lazy-interop-")) {
        await rm(temp,{recursive:true,force:true});
    }
}
