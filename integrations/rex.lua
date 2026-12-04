-- Return an installer so callers choose explicit binaries without changing Rex defaults.
return function(options)
  if type(options) ~= "table" or type(options.sesh) ~= "string"
      or type(options.rex) ~= "string" or type(options.server) ~= "string" then
    error("sesh Rex integration requires sesh, rex and server paths")
  end
  rex.action{
    name = "sesh_picker",
    title = "Sesh: Agents and Sessions",
    description = "Open the live agent picker; Ctrl+F finds a directory.",
    run = function(ctx)
      if not ctx.client_id or not ctx.block_id then
        error("Sesh picker needs an originating Rex app and pane")
      end
      local result, err = rex.exec({
        options.sesh, "picker", "--rex", "--launch",
        "--client", ctx.client_id, "--origin", ctx.block_id,
        "--rex-binary", options.rex, "--rex-server", options.server,
      }, { timeout = 20 })
      if not result then error(err) end
      if not result.ok then error(result.stderr) end
    end,
  }
  rex.bind("ctrl+b>t", "sesh_picker")
end
