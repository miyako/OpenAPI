property worker : 4D.SystemWorker
property currentDirectory : 4D.Folder
property state; options; event; facade : Object
property target; buffer; epoch; diagnostic; command : Text
property closing; finalized; ready : Boolean

Class constructor($target : Text; $options : Object; $state : Object; $event : Object; $facade : Object)
	This.target:=$target
	This.options:=$options
	This.state:=$state
	This.event:=$event
	This.facade:=$facade
	This.buffer:=""
	This.diagnostic:=""
	This.epoch:=$state.epoch
	This.closing:=False
	This.finalized:=False
	This.ready:=False
	This.command:=""

Function launch()
	var $resolved : Object
	var $command; $key; $subcommand; $pathText; $previous : Text
	var $value : Variant
	var $adapter : cs._Process
	var $defaultProject : 4D.Folder
	var CLI_LastErrors : Collection
	This.notify("starting")
	$resolved:=cs._CLI.new("openapi"; This.target).resolve()
	If (Not($resolved.ok))
		This.fail($resolved.error.message)
		return
	End if
	For each ($key; OB Keys(This.options))
		If (New collection("mock"; "project"; "file"; "listen"; "token"; "allowLAN").indexOf($key)<0)
			This.fail("Unknown OpenAPI server option: "+$key)
			return
		End if
	End for each
	$subcommand:="serve"
	If (Value type(This.options.mock)#Is undefined)
		If (Value type(This.options.mock)#Is boolean)
			This.fail("mock option must be Boolean")
			return
		End if
		If (This.options.mock)
			$subcommand:="mock"
		End if
	End if
	$adapter:=cs._Process.new()
	$command:=$adapter.quote($resolved.file.path)+" "+$subcommand+" --protocol"
	If (Value type(This.options.listen)#Is undefined)
		If (Value type(This.options.listen)#Is text)
			This.fail("listen option must be Text")
			return
		End if
		If ((Length(This.options.listen)>256) | (Position(Char(0); This.options.listen; *)>0))
			This.fail("Invalid listen address")
			return
		End if
		$command+=" --listen "+$adapter.quote(This.options.listen)
	End if
	If (Value type(This.options.token)#Is undefined)
		If (Value type(This.options.token)#Is text)
			This.fail("token option must be Text")
			return
		End if
		If (Position(Char(0); This.options.token; *)>0)
			This.fail("NUL is not permitted in token")
			return
		End if
		If (This.options.token#"")
			$command+=" --token "+$adapter.quote(This.options.token)
		End if
	End if
	If (Value type(This.options.allowLAN)#Is undefined)
		If (Value type(This.options.allowLAN)#Is boolean)
			This.fail("allowLAN option must be Boolean")
			return
		End if
		If (This.options.allowLAN)
			$command+=" --allow-lan"
		End if
	End if
	If (Value type(This.options.file)#Is undefined)
		$value:=This.options.file
		Case of
			: (Value type($value)=Is text)
				$pathText:=$value
			: (OB Instance of($value; 4D.File))
				$pathText:=File($value.platformPath; fk platform path).path
				If (Is Windows)
					$pathText:=$value.platformPath
				End if
			Else
				This.fail("file option must be Text or 4D.File")
				return
		End case
		If (Position(Char(0); $pathText; *)>0)
			This.fail("NUL is not permitted in file path")
			return
		End if
		If ($pathText#"")
			$command+=" --file "+$adapter.quote($pathText)
		End if
	Else
		If (Value type(This.options.project)#Is undefined)
			$value:=This.options.project
			Case of
				: (Value type($value)=Is text)
					$pathText:=$value
				: (OB Instance of($value; 4D.Folder))
					$pathText:=Folder($value.platformPath; fk platform path).path
					If (Is Windows)
						$pathText:=$value.platformPath
					End if
				: (OB Instance of($value; 4D.File))
					$pathText:=File($value.platformPath; fk platform path).path
					If (Is Windows)
						$pathText:=$value.platformPath
					End if
				Else
					This.fail("project option must be Text, 4D.Folder or 4D.File")
					return
			End case
		Else
			$defaultProject:=Folder(fk database folder; *)
			$pathText:=Folder($defaultProject.platformPath; fk platform path).path
			If (Is Windows)
				$pathText:=$defaultProject.platformPath
			End if
		End if
		If (Position(Char(0); $pathText; *)>0)
			This.fail("NUL is not permitted in project path")
			return
		End if
		If ($pathText#"")
			$command+=" --project "+$adapter.quote($pathText)
		End if
	End if
	This.currentDirectory:=$resolved.file.parent
	This.command:=$command
	$previous:=Method called on error(ek local)
	CLI_LastErrors:=Null
	ON ERR CALL("_CaptureError"; ek local)
	This.worker:=4D.SystemWorker.new(This.command; This)
	ON ERR CALL($previous; ek local)
	If ((This.worker=Null) | (CLI_LastErrors#Null))
		CLI_LastErrors:=Null
		This.fail("Could not launch bundled openapi CLI")
	End if

Function notify($kind : Text)
	var $status : Object
	$status:=New object("kind"; $kind; "status"; This.state.status; "url"; This.state.url; "specUrl"; This.state.specUrl; "error"; This.state.error; "epoch"; This.state.epoch; "port"; This.state.port; "finished"; This.state.finished)
	CALL WORKER("OpenAPI.callbacks."+This.epoch; "_OpenAPICallback"; "notify"; This.state; This.event; This.facade; $kind; $status)

Function get dataType()->$value : Text
	$value:="text"

Function get encoding()->$value : Text
	$value:="UTF-8"

Function get hideWindow()->$value : Boolean
	$value:=True

Function onData($worker : 4D.SystemWorker; $event : Object)
	var $position : Integer
	var $line; $previous : Text
	var $message : Variant
	var CLI_LastErrors : Collection
	If (This.closing)
		return
	End if
	This.buffer+=$event.data
	If (Length(This.buffer)>262144)
		This.fail("OpenAPI server output exceeded frame limit")
		This.stop()
		return
	End if
	$position:=Position(Char(10); This.buffer; *)
	While ($position>0)
		$line:=Substring(This.buffer; 1; $position-1)
		This.buffer:=Substring(This.buffer; $position+1)
		$previous:=Method called on error(ek local)
		CLI_LastErrors:=Null
		ON ERR CALL("_CaptureError"; ek local)
		$message:=JSON Parse($line)
		ON ERR CALL($previous; ek local)
		If ((CLI_LastErrors#Null) | (Value type($message)#Is object))
			This.fail("Invalid OpenAPI server output")
			This.stop()
			return
		End if
		If ((Value type($message.protocol)#Is real) & (Value type($message.protocol)#Is longint))
			This.fail("Invalid OpenAPI protocol type")
			This.stop()
			return
		End if
		If (($message.protocol#1) | (Value type($message.kind)#Is text))
			This.fail("Unsupported OpenAPI server protocol")
			This.stop()
			return
		End if
		If ($message.kind="ready")
			If ((Value type($message.url)#Is text) | ((Value type($message.port)#Is real) & (Value type($message.port)#Is longint)))
				This.fail("Invalid OpenAPI server ready frame")
				This.stop()
				return
			End if
			Use (This.state)
				This.state.port:=Int($message.port)
				This.state.url:=$message.url
				If (Value type($message.specUrl)=Is text)
					This.state.specUrl:=$message.specUrl
				End if
				This.state.status:="running"
			End use
			This.ready:=True
			This.notify("running")
		End if
		$position:=Position(Char(10); This.buffer; *)
	End while

Function onDataError($worker : 4D.SystemWorker; $event : Object)
	This.diagnostic:=Substring(This.diagnostic+$event.data; 1; 4096)

Function onError($worker : 4D.SystemWorker; $event : Object)
	If (Length(This.diagnostic)>0)
		This.fail(This.diagnostic)
	Else
		This.fail("OpenAPI system worker failed")
	End if

Function onTerminate($worker : 4D.SystemWorker; $event : Object)
	If (Not(This.closing) & (This.state.status#"failed"))
		If (Length(This.diagnostic)>0)
			This.fail(This.diagnostic)
		Else
			This.fail("OpenAPI server exited unexpectedly: "+String($worker.exitCode))
		End if
	End if
	This.finish()

Function fail($message : Text)
	If (This.state.finished)
		return
	End if
	Use (This.state)
		This.state.status:="failed"
		This.state.error:=$message
		This.state.url:=""
		This.state.specUrl:=""
	End use
	This.closing:=True
	If (This.worker#Null)
		This.worker.closeInput()
	Else
		This.finish()
	End if

Function stop()
	This.closing:=True
	Use (This.state)
		This.state.stopRequested:=True
	End use
	If (This.worker#Null)
		This.worker.closeInput()
	Else
		This.finish()
	End if

Function force()
	This.closing:=True
	Use (This.state)
		This.state.stopRequested:=True
	End use
	If (This.worker#Null)
		This.worker.terminate()
	Else
		This.finish()
	End if

Function finish()
	If (This.finalized)
		return
	End if
	This.finalized:=True
	_OpenAPIWorker("release"; ""; New object; This.state; New object; New object)
	Use (This.state)
		If (This.state.status#"failed")
			This.state.status:="stopped"
		End if
		This.state.url:=""
		This.state.specUrl:=""
		This.state.finished:=True
	End use
	This.worker:=Null
	This.buffer:=""
	This.options:=Null
	This.notify(This.state.status)
	This.event:=Null
	This.facade:=Null
