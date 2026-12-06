property _cli : cs._CLI
property state : Object

Class constructor($target : Text)
	This._cli:=cs._CLI.new("openapi"; $target)

Function version()->$result : Object
	$result:=This._decode(This._cli.execute(New collection("--version")); "version"; Is text)

Function probe($text : Text)->$result : Object
	$result:=This._decode(This._cli.execute(New collection("probe"; "--text"; $text)); "text"; Is text)

Function inspect($project : Variant)->$result : Object
	var $args : Collection
	var $targetProject : Variant
	$targetProject:=$project
	If ((Value type($targetProject)=Is undefined) | ($targetProject=Null))
		$targetProject:=Folder(fk database folder; *)
	Else
		If (Value type($targetProject)=Is text)
			If ($targetProject="")
				$targetProject:=Folder(fk database folder; *)
			End if
		End if
	End if
	$args:=New collection("inspect"; "--project"; $targetProject; "--protocol")
	$result:=This._decode(This._cli.execute($args); "project"; Is object)

Function generate($options : Object)->$result : Object
	var $args : Collection
	var $opts : Object
	var $proj : Variant
	$opts:=$options
	If ($opts=Null)
		$opts:=New object
	End if
	$args:=New collection("generate"; "--protocol")
	$proj:=$opts.project
	If ((Value type($proj)=Is undefined) | ($proj=Null))
		$proj:=Folder(fk database folder; *)
	Else
		If (Value type($proj)=Is text)
			If ($proj="")
				$proj:=Folder(fk database folder; *)
			End if
		End if
	End if
	$args.push("--project"; $proj)
	If ((Value type($opts.output)#Is undefined) & ($opts.output#Null))
		$args.push("--output"; $opts.output)
	End if
	If (Value type($opts.format)=Is text)
		If ($opts.format#"")
			$args.push("--format"; $opts.format)
		End if
	End if
	If ((Value type($opts.config)#Is undefined) & ($opts.config#Null))
		$args.push("--config"; $opts.config)
	End if
	If ((Value type($opts.overlay)#Is undefined) & ($opts.overlay#Null))
		$args.push("--overlay"; $opts.overlay)
	End if
	If (Bool($opts.strict))
		$args.push("--strict")
	End if
	If (Bool($opts.offline))
		$args.push("--offline")
	End if
	If (Bool($opts.noDependencies))
		$args.push("--no-dependencies")
	End if
	If (Bool($opts.emitIR))
		$args.push("--emit-ir")
	End if
	If (Bool($opts.emitManifest))
		$args.push("--emit-manifest")
	End if
	$result:=This._decode(This._cli.execute($args); "spec"; Is text)

Function validate($file : Variant; $strict : Boolean)->$result : Object
	var $args : Collection
	If ((Value type($file)=Is undefined) | ($file=Null))
		return New object("ok"; False; "error"; New object("code"; "invalid_argument"; "message"; "Specification file is required"))
	End if
	$args:=New collection("validate"; "--file"; $file; "--protocol")
	$result:=This._decode(This._cli.execute($args); "valid"; Is boolean)

Function diff($oldFile : Variant; $newFile : Variant; $strict : Boolean)->$result : Object
	var $args : Collection
	If ((Value type($oldFile)=Is undefined) | ($oldFile=Null) | (Value type($newFile)=Is undefined) | ($newFile=Null))
		return New object("ok"; False; "error"; New object("code"; "invalid_argument"; "message"; "Both baseline and candidate specification files are required"))
	End if
	$args:=New collection("diff"; "--old"; $oldFile; "--new"; $newFile; "--protocol")
	If ($strict)
		$args.push("--strict")
	End if
	$result:=This._decode(This._cli.execute($args); "changes"; Is collection)

Function export($options : Object)->$result : Object
	var $args : Collection
	var $opts : Object
	var $proj : Variant
	$opts:=$options
	If ($opts=Null)
		$opts:=New object
	End if
	$args:=New collection("export"; "--protocol")
	If ((Value type($opts.file)#Is undefined) & ($opts.file#Null))
		$args.push("--file"; $opts.file)
	Else
		$proj:=$opts.project
		If ((Value type($proj)=Is undefined) | ($proj=Null))
			$proj:=Folder(fk database folder; *)
		End if
		$args.push("--project"; $proj)
	End if
	If (Value type($opts.target)=Is text)
		If ($opts.target#"")
			$args.push("--target"; $opts.target)
		End if
	End if
	If ((Value type($opts.output)#Is undefined) & ($opts.output#Null))
		$args.push("--output"; $opts.output)
	End if
	If (Value type($opts.namespace)=Is text)
		If ($opts.namespace#"")
			$args.push("--namespace"; $opts.namespace)
		End if
	End if
	If (Value type($opts.baseURL)=Is text)
		If ($opts.baseURL#"")
			$args.push("--base-url"; $opts.baseURL)
		End if
	End if
	$result:=This._decode(This._cli.execute($args); "code"; Is text)

Function init($project : Variant)->$result : Object
	var $args : Collection
	var $targetProject : Variant
	$targetProject:=$project
	If ((Value type($targetProject)=Is undefined) | ($targetProject=Null))
		$targetProject:=Folder(fk database folder; *)
	End if
	$args:=New collection("init"; "--project"; $targetProject; "--protocol")
	$result:=This._decode(This._cli.execute($args); "initialized"; Is boolean)

Function start($options : Object; $event : Object)->$state : Object
	var $opts; $evt : Object
	var $rejected : cs.OpenAPI
	$state:=New shared object("status"; "starting"; "url"; ""; "specUrl"; ""; "error"; ""; "port"; 0; "epoch"; Generate UUID; "stopRequested"; False; "finished"; False; "callbackError"; "")
	$opts:=$options
	If ($opts=Null)
		$opts:=New object
	End if
	$evt:=$event
	If ($evt=Null)
		$evt:=New object
	End if
	If (Value type($evt.onStatus)#Is undefined)
		If ((Value type($evt.onStatus)#Is object) | Not(OB Instance of($evt.onStatus; 4D.Function)))
			Use ($state)
				$state.status:="failed"
				$state.error:="onStatus must be a Formula or function"
				$state.finished:=True
			End use
			return $state
		End if
	End if
	If (This.state#Null)
		If (Not(This.state.finished))
			Use ($state)
				$state.status:="failed"
				$state.error:="This OpenAPI controller already owns an active server"
				$state.finished:=True
			End use
			$rejected:=cs.OpenAPI.new(This._cli.target)
			$rejected.state:=$state
			CALL WORKER("OpenAPI.callbacks."+$state.epoch; "_OpenAPICallback"; "notify"; $state; $evt; $rejected; "failed"; New object("kind"; "failed"; "status"; "failed"; "url"; ""; "specUrl"; ""; "error"; $state.error; "port"; 0; "epoch"; $state.epoch; "finished"; True))
			return $state
		End if
	End if
	This.state:=$state
	CALL WORKER(".openapi"; "_OpenAPIWorker"; "start"; This._cli.target; $opts; $state; $evt; This)

Function stop()
	If (This.state#Null)
		If (Not(This.state.finished))
			CALL WORKER(".openapi"; "_OpenAPIWorker"; "stop"; ""; New object; This.state; New object; This)
		End if
	End if

Function terminate()->$terminated : Boolean
	var $signal : 4D.Signal
	var $deadline; $forceAt : Real
	var $forced : Boolean
	If (Current process name=".openapi")
		return False
	End if
	$deadline:=Milliseconds+15000
	$forceAt:=Milliseconds+3500
	$forced:=False
	$signal:=New signal
	CALL WORKER(".openapi"; "_OpenAPIWorker"; "terminate"; ""; New object; New object; New object; New object; $signal)
	If (Not($signal.wait(5)))
		return False
	End if
	Repeat
		$signal:=New signal
		CALL WORKER(".openapi"; "_OpenAPIWorker"; "active"; ""; New object; New object; New object; New object; $signal)
		If (Not($signal.wait(5)))
			return False
		End if
		If (Not($signal.active))
			return True
		End if
		If (Not($forced) & (Milliseconds>$forceAt))
			$forced:=True
			CALL WORKER(".openapi"; "_OpenAPIWorker"; "force"; ""; New object; New object; New object; New object)
		End if
		DELAY PROCESS(Current process; 6)
	Until (Milliseconds>$deadline)
	$terminated:=False

Function _decode($result : Object; $field : Text; $expectedType : Integer)->$decoded : Object
	var $payload : Variant
	var $previous : Text
	var $parseErrors : Collection
	var CLI_LastErrors : Collection
	var $type : Integer
	$type:=Is text
	If (Count parameters>=3)
		$type:=$expectedType
	End if
	If (Not($result.ok))
		return $result
	End if
	$previous:=Method called on error(ek local)
	CLI_LastErrors:=Null
	ON ERR CALL("_CaptureError"; ek local)
	$payload:=JSON Parse($result.stdout)
	ON ERR CALL($previous; ek local)
	$parseErrors:=CLI_LastErrors
	CLI_LastErrors:=Null
	If (($parseErrors#Null) | (Value type($payload)#Is object))
		$result.ok:=False
		$result.error:=New object("code"; "invalid_protocol"; "message"; "CLI response must be a JSON object"; "details"; $parseErrors)
		return $result
	End if
	If ((Value type($payload.protocol)#Is real) & (Value type($payload.protocol)#Is longint))
		$result.ok:=False
		$result.error:=New object("code"; "invalid_protocol"; "message"; "Unsupported CLI protocol version")
		return $result
	End if
	If (($payload.protocol#1) | (Value type($payload[$field])#$type))
		$result.ok:=False
		$result.error:=New object("code"; "invalid_protocol"; "message"; "Unsupported CLI protocol version")
		return $result
	End if
	$result.value:=$payload
	$decoded:=$result
