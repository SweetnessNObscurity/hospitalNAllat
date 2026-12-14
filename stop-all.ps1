$svcs = "auth","departments","doctors","wards","patients","appointments","medcards","medications","prescriptions","email","gateway" 
foreach ($s in $svcs) {
Stop-Process -Name $s -ErrorAction SilentlyContinue
}