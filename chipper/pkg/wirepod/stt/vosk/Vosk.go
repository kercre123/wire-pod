package wirepod_vosk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"time"

	vosk "github.com/kercre123/vosk-api/go"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	sr "github.com/kercre123/wire-pod/chipper/pkg/wirepod/speechrequest"
)

var GrammerEnable bool = false

var Name string = "vosk"

var model *vosk.VoskModel
var recsmu sync.Mutex

var grmRecs []*ARec
var gpRecs []*ARec

var modelLoaded bool

type ARec struct {
	InUse bool
	Stale bool
	Rec   *vosk.VoskRecognizer
}

var Grammer string

func Init() error {
	if os.Getenv("VOSK_WITH_GRAMMER") == "true" {
		fmt.Println("Initializing vosk with grammer optimizations")
		GrammerEnable = true
	}
	if vars.Config().PastInitialSetup {
		vosk.SetLogLevel(-1)
		if err := loadModel(); err != nil {
			return err
		}
		logger.Println("VOSK initiated successfully")
		runTest()
	}
	return nil
}

func freeRecs(recs []*ARec) {
	for _, rec := range recs {
		if rec.InUse {
			rec.Stale = true
		} else {
			rec.Rec.Free()
		}
	}
}

func loadModel() error {
	recsmu.Lock()
	defer recsmu.Unlock()
	sttLanguage := vars.Config().STT.Language
	if len(sttLanguage) == 0 {
		sttLanguage = "en-US"
	}
	modelPath := filepath.Join(vars.VoskModelPath, sttLanguage, "model")
	if _, err := os.Stat(modelPath); err != nil {
		fmt.Println("Path does not exist: " + modelPath)
		return err
	}
	if modelLoaded {
		logger.Println("A model was already loaded, freeing all recognizers and model")
		freeRecs(grmRecs)
		freeRecs(gpRecs)
		gpRecs = nil
		grmRecs = nil
		model.Free()
		model = nil
		modelLoaded = false
	}
	logger.Println("Opening VOSK model (" + modelPath + ")")
	aModel, err := vosk.NewModel(modelPath)
	if err != nil {
		return err
	}
	if reflect.ValueOf(aModel).Elem().Field(0).IsNil() {
		return errors.New("vosk model could not be loaded: " + modelPath)
	}
	model = aModel
	if GrammerEnable {
		logger.Println("Initializing grammer list")
		Grammer = GetGrammerList(vars.Config().STT.Language)
	}
	modelLoaded = true

	logger.Println("Initializing VOSK recognizers")
	if GrammerEnable {
		rec, err := newRec(true)
		if err != nil {
			return err
		}
		grmRecs = append(grmRecs, rec)
	}
	rec, err := newRec(false)
	if err != nil {
		return err
	}
	gpRecs = append(gpRecs, rec)
	return nil
}

func runTest() {
	// make sure recognizer is all loaded into RAM
	logger.Println("Running recognizer test")
	var withGrm bool
	if GrammerEnable {
		logger.Println("Using grammer-optimized recognizer")
		withGrm = true
	} else {
		logger.Println("Using general recognizer")
		withGrm = false
	}
	arec, err := getRec(withGrm)
	if err != nil {
		logger.Println("Vosk test failed: " + err.Error())
		return
	}
	defer releaseRec(arec)
	rec := arec.Rec
	sttTestPath := "./stttest.pcm"
	if runtime.GOOS == "android" {
		sttTestPath = vars.AndroidPath + "/static/stttest.pcm"
	}
	pcmBytes, _ := os.ReadFile(sttTestPath)
	var micData [][]byte
	cTime := time.Now()
	micData = sr.SplitVAD(pcmBytes)
	for _, sample := range micData {
		rec.AcceptWaveform(sample)
	}
	transcribedText := finalText(rec)
	tTime := time.Now().Sub(cTime)
	logger.Println("Text (from test):", transcribedText)
	if tTime.Seconds() > 3 {
		logger.Println("Vosk test took a while, performance may be degraded. (" + fmt.Sprint(tTime) + ")")
	}
	logger.Println("Vosk test successful! (Took " + fmt.Sprint(tTime) + ")")

}

func newRec(withGrm bool) (*ARec, error) {
	var rec *vosk.VoskRecognizer
	var err error
	if withGrm {
		rec, err = vosk.NewRecognizerGrm(model, 16000.0, Grammer)
	} else {
		rec, err = vosk.NewRecognizer(model, 16000.0)
	}
	if err != nil {
		return nil, err
	}
	return &ARec{Rec: rec}, nil
}

func getRec(withGrm bool) (*ARec, error) {
	recsmu.Lock()
	defer recsmu.Unlock()
	if !modelLoaded {
		return nil, errors.New("no vosk model is loaded")
	}
	recs := &gpRecs
	if withGrm {
		recs = &grmRecs
	}
	for _, rec := range *recs {
		if !rec.InUse {
			rec.InUse = true
			return rec, nil
		}
	}
	rec, err := newRec(withGrm)
	if err != nil {
		return nil, err
	}
	rec.InUse = true
	*recs = append(*recs, rec)
	return rec, nil
}

func releaseRec(rec *ARec) {
	recsmu.Lock()
	defer recsmu.Unlock()
	rec.InUse = false
	if rec.Stale {
		rec.Rec.Free()
		return
	}
	rec.Rec.Reset()
}

func finalText(rec *vosk.VoskRecognizer) string {
	var jres struct {
		Text string `json:"text"`
	}
	json.Unmarshal([]byte(rec.FinalResult()), &jres)
	return jres.Text
}

func STT(req sr.SpeechRequest) (string, error) {
	logger.Println("(Bot " + req.Device + ", Vosk) Processing...")
	var withGrm bool
	if (vars.Config().Knowledge.IntentGraph || req.IsKG) || !GrammerEnable {
		logger.Println("Using general recognizer")
		withGrm = false
	} else {
		logger.Println("Using grammer-optimized recognizer")
		withGrm = true
	}
	arec, err := getRec(withGrm)
	if err != nil {
		return "", err
	}
	defer releaseRec(arec)
	rec := arec.Rec
	rec.SetWords(1)
	rec.AcceptWaveform(req.FirstReq)
	req.DetectEndOfSpeech()
	for {
		chunk, err := req.GetNextStreamChunk()
		if err != nil {
			return "", err
		}
		speechIsDone, doProcess := req.DetectEndOfSpeech()
		if doProcess {
			rec.AcceptWaveform(chunk)
		}
		if speechIsDone {
			break
		}
	}
	transcribedText := finalText(rec)
	logger.Println("Bot " + req.Device + " Transcribed text: " + transcribedText)
	return transcribedText, nil
}
