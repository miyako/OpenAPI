//%attributes = {"invisible":true}
#DECLARE($operation : Text; $target : Text; $options : Object; $state : Object; $event : Object; $facade : Object; $signal : 4D.Signal)
var OpenAPI_Agent : cs._OpenAPIAgent
var OpenAPI_State : Object
Case of
	: ($operation="start")
		If (OpenAPI_State#Null)
			If (Not(OpenAPI_State.finished))
				Use ($state)
					$state.status:="failed"
					$state.error:="An OpenAPI server is already active in this instance"
					$state.finished:=True
				End use
				CALL WORKER("OpenAPI.callbacks."+$state.epoch; "_OpenAPICallback"; "notify"; $state; $event; $facade; "failed"; New object("kind"; "failed"; "status"; "failed"; "url"; ""; "specUrl"; ""; "error"; $state.error; "port"; 0; "epoch"; $state.epoch; "finished"; True))
				If ($signal#Null)
					$signal.trigger()
				End if
				return
			End if
		End if
		OpenAPI_State:=$state
		OpenAPI_Agent:=cs._OpenAPIAgent.new($target; $options; $state; $event; $facade)
		OpenAPI_Agent.launch()
	: ($operation="stop")
		If (OpenAPI_Agent#Null)
			If ((OpenAPI_State=Null) | ($state=Null))
				OpenAPI_Agent.stop()
			Else
				If (OpenAPI_State.epoch=$state.epoch)
					OpenAPI_Agent.stop()
				End if
			End if
		End if
	: ($operation="force")
		If (OpenAPI_Agent#Null)
			If ((OpenAPI_State=Null) | ($state=Null))
				OpenAPI_Agent.force()
			Else
				If (OpenAPI_State.epoch=$state.epoch)
					OpenAPI_Agent.force()
				End if
			End if
		End if
	: ($operation="terminate")
		If (OpenAPI_Agent#Null)
			OpenAPI_Agent.stop()
		End if
	: ($operation="release")
		If (OpenAPI_State#Null)
			If (OpenAPI_State.epoch=$state.epoch)
				OpenAPI_Agent:=Null
				OpenAPI_State:=Null
			End if
		End if
	: ($operation="active")
		Use ($signal)
			$signal.active:=(OpenAPI_Agent#Null)
		End use
End case
If ($signal#Null)
	$signal.trigger()
End if
