$svcs = "auth","departments","doctors","wards","patients","appointments","medcards","medications","prescriptions","email","gateway"     
foreach ($s in $svcs) { go build -o "bin/$s.exe" "./cmd/$s" }