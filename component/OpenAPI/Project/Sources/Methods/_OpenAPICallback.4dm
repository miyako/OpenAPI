//%attributes = {"invisible":true}
#DECLARE($action : Text; $state : Object; $event : Object; $facade : Object; $kind : Text; $status : Object)
var $previous; $err : Text
var CLI_LastErrors : Collection
Case of
	: ($action="notify")
		If ($event#Null)
			If (OB Instance of($event.onStatus; 4D.Function))
				$previous:=Method called on error(ek local)
				CLI_LastErrors:=Null
				ON ERR CALL("_CaptureError"; ek local)
				$event.onStatus.call($event; $status; $facade)
				ON ERR CALL($previous; ek local)
				If (CLI_LastErrors#Null)
					$err:=JSON Stringify(CLI_LastErrors)
					CLI_LastErrors:=Null
					Use ($state)
						If ($state.callbackError="")
							$state.callbackError:=$err
						End if
					End use
				End if
			End if
		End if
		If ($state.finished)
			KILL WORKER
		End if
End case
