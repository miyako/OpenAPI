//%attributes = {"invisible":true}
var $ignored : Integer
var $parameter; $name; $target : Text
var $folderPath : Text
var $request; $result; $report; $state; $health : Object
var $tool : cs.OpenAPI.OpenAPI
var $requestFile; $statusFile; $specFile; $renamedExecutable : 4D.File
var $sampleDir : 4D.Folder
var $cases : Collection
var $invalid : Variant
var $deadline : Real
var HOST_StatusFile : 4D.File
var HOST_Phase : Text
var HOST_PreviousHandler : Text
var HOST_Report : Object

$ignored:=Get database parameter(User param value; $parameter)
If (Is Windows)
	$requestFile:=File($parameter; fk platform path)
Else
	$requestFile:=File($parameter; fk posix path)
End if
$request:=JSON Parse($requestFile.getText())
If (Is Windows)
	$statusFile:=File($request.status; fk platform path)
Else
	$statusFile:=File($request.status; fk posix path)
End if
$statusFile.setText("{\"success\":false,\"phase\":\"starting\"}")
HOST_StatusFile:=$statusFile
HOST_Phase:="constructor"
HOST_PreviousHandler:=Method called on error(ek local)
ON ERR CALL("Host_error"; ek local)

$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$tool:=cs.OpenAPI.OpenAPI.new($target)
$cases:=New collection("world"; "path with spaces"; "quote \" and \\ slash"; "line\nbreak"; "日本語"; "$() ; & % !")
$report:=New object("success"; True; "finished"; False; "cases"; New collection)
HOST_Report:=$report
$report.compiled:=$tool._cli.compiled

HOST_Phase:="renamed executable"
If (Is Windows)
	$renamedExecutable:=File($request.executable; fk platform path)
Else
	$renamedExecutable:=File($request.executable; fk posix path)
End if
$report.renamedExecutable:=cs.OpenAPI._Process.new().execute($renamedExecutable; New collection("--version"))
If (Not($report.renamedExecutable.ok))
	$report.success:=False
End if

HOST_Phase:="feature cases"
If ($request.expectCompiled#$report.compiled)
	$report.success:=False
End if
For each ($name; $cases)
	$result:=$tool.probe($name)
	$report.cases.push($result)
	If (Not($result.ok))
		$report.success:=False
	Else
		If ($result.value.text#$name)
			$report.success:=False
		End if
	End if
End for each

$result:=$tool.probe("")
$report.invalid:=$result
If ($result.ok | ($result.exitCode#2))
	$report.success:=False
End if

$result:=$tool.version()
$report.version:=$result
If (Not($result.ok))
	$report.success:=False
Else
	If ($result.value.version#"1.1.11")
		$report.success:=False
	End if
End if

HOST_Phase:="missing executable"
$result:=cs.OpenAPI._CLI.new("missing-cli"; $target).execute(New collection("--version"))
$report.missing:=$result
If ($result.error.code#"missing_executable")
	$report.success:=False
End if
$result:=cs.OpenAPI.OpenAPI.new("unsupported-arm-target").version()
$report.unsupported:=$result
If ($result.error.code#"unsupported_architecture")
	$report.success:=False
End if

HOST_Phase:="launch failure"
$result:=cs.OpenAPI._Process.new().execute($requestFile; New collection)
$report.launch:=$result
If ($result.error.code#"launch_failed")
	$report.success:=False
End if

HOST_Phase:="malformed protocol"
$result:=$tool._decode(New object("ok"; True; "stdout"; "not json"; "stderr"; ""; "exitCode"; 0); "text")
$report.protocol:=$result
If ($result.error.code#"invalid_protocol")
	$report.success:=False
End if
$report.protocolTypes:=New collection
For each ($name; New collection("{\"protocol\":true,\"text\":\"invalid\"}"; "{\"protocol\":false,\"text\":\"invalid\"}"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0); "text")
	$report.protocolTypes.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each
$result:=$tool._decode(New object("ok"; True; "stdout"; "{\"protocol\":null,\"text\":\"invalid\"}"; "stderr"; ""; "exitCode"; 0); "text")
$report.protocolNull:=$result
If ($result.ok | ($result.error.code#"invalid_protocol"))
	$report.success:=False
End if
$report.protocolScalars:=New collection
For each ($name; New collection("true"; "false"; "null"; "1"; "[]"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0); "text")
	$report.protocolScalars.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each

HOST_Phase:="File argument"
$result:=cs.OpenAPI._CLI.new("openapi"; $target).execute(New collection("probe"; "--text"; $requestFile))
$report.fileArgument:=$result
If (Not($result.ok))
	$report.success:=False
Else
	If (JSON Parse($result.stdout).text#$parameter)
		$report.success:=False
	End if
End if

$report.rejectedArguments:=New collection
HOST_Phase:="scalar arguments"
For each ($invalid; New collection(123; 1.25; True; False; Null; Current date; Current time; New collection; New object))
	$result:=cs.OpenAPI._Process.new().execute($requestFile; New collection($invalid))
	$report.rejectedArguments.push(New object("type"; Value type($invalid); "result"; $result))
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each

$report.rejectedNul:=New collection
HOST_Phase:="NUL arguments"
For each ($name; New collection(Char(0)+"prefix"; "middle"+Char(0)+"suffix"; "trailing"+Char(0)))
	$result:=cs.OpenAPI._Process.new().execute($requestFile; New collection($name))
	$report.rejectedNul.push($result)
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each

$report.missingFile:=cs.OpenAPI._Process.new().execute(Null; New collection)
$report.missingArguments:=cs.OpenAPI._Process.new().execute($requestFile; Null)
If ($report.missingFile.ok | ($report.missingFile.error.code#"invalid_argument"))
	$report.success:=False
End if
If ($report.missingArguments.ok | ($report.missingArguments.error.code#"invalid_argument"))
	$report.success:=False
End if

HOST_Phase:="Folder argument"
$result:=cs.OpenAPI._CLI.new("openapi"; $target).execute(New collection("probe"; "--text"; $requestFile.parent))
$report.folderArgument:=$result
$folderPath:=$requestFile.parent.path
If (Is Windows)
	$folderPath:=$requestFile.parent.platformPath
End if
If (Not($result.ok))
	$report.success:=False
Else
	If (JSON Parse($result.stdout).text#$folderPath)
		$report.success:=False
	End if
End if

HOST_Phase:="OpenAPI commands"
$sampleDir:=$requestFile.parent.folder("openapi_host_sample_"+Generate UUID)
$sampleDir.folder("Project").create()
$sampleDir.folder("Project/Sources/Classes").create()
$sampleDir.file("Project/Sample.4DProject").setText("{\"compatibilityVersion\":2000}")
$sampleDir.file("Project/Sources/Classes/Company.4dm").setText("// openapi:tag Companies\n// openapi:summary List companies\nFunction getCompanies()->$res : Collection\n\t$res:=New collection\n")

$result:=$tool.init($sampleDir)
$report.init:=$result
If (Not($result.ok) | (Not(Bool($result.value.initialized))))
	$report.success:=False
End if

$result:=$tool.inspect($sampleDir)
$report.inspect:=$result
If (Not($result.ok) | ($result.value.project=Null))
	$report.success:=False
End if

$specFile:=$sampleDir.file("openapi.spec.json")
$result:=$tool.generate(New object("project"; $sampleDir; "output"; $specFile; "format"; "json"))
$report.generate:=$result
If (Not($result.ok) | (Not($specFile.exists)) | (String($result.value.spec)=""))
	$report.success:=False
End if

$result:=$tool.validate($specFile)
$report.validate:=$result
If (Not($result.ok) | (Not(Bool($result.value.valid))))
	$report.success:=False
End if

$result:=$tool.diff($specFile; $specFile)
$report.diff:=$result
If (Not($result.ok) | (Value type($result.value.changes)#Is collection))
	$report.success:=False
End if

$result:=$tool.export(New object("file"; $specFile; "target"; "typescript"))
$report.exportTS:=$result
If (Not($result.ok) | (String($result.value.code)=""))
	$report.success:=False
End if

HOST_Phase:="OpenAPI server lifecycle"
$state:=$tool.start(New object("project"; $sampleDir; "listen"; "127.0.0.1:0"))
$deadline:=Milliseconds+10000
While ((Milliseconds<$deadline) & ($state.status="starting"))
	DELAY PROCESS(Current process; 5)
End while
$report.serverStatus:=$state.status
$report.serverUrl:=$state.url
If ($state.status="running")
	$health:=4D.HTTPRequest.new("http://127.0.0.1:"+String($state.port)+"/health").wait()
	$report.serverHealthStatus:=$health.response.status
	If ($health.response.status#200)
		$report.success:=False
	End if
Else
	$report.success:=False
End if
$report.serverTerminated:=$tool.terminate()
If (Not($report.serverTerminated))
	$report.success:=False
End if

If ($sampleDir.exists)
	$sampleDir.delete(fk recursive)
End if

$report.finished:=True
ON ERR CALL(HOST_PreviousHandler; ek local)
$statusFile.setText(JSON Stringify($report))
HOST_StatusFile:=Null
HOST_Phase:=""
HOST_PreviousHandler:=""
QUIT 4D
