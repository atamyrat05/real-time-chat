package handler

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"server/internal/helper"
	"server/internal/models"
	"server/internal/service/repository"
	"server/pkg/constants"
	package_log "server/pkg/logging"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ChatHandler struct {
	logger  *package_log.Logger
	service repository.ChatService
}

func NewChatHandler(logger *package_log.Logger, service repository.ChatService) *ChatHandler {
	return &ChatHandler{
		logger:  logger,
		service: service,
	}

}

func (h *ChatHandler) ChatRegisterRoutes(r *gin.RouterGroup) {
	r.GET("/get-users-chat-history", h.getUserChatHistroies)
	r.GET("/get-user-chats/:partnerId", h.getUserChatsWithPartner)
	r.POST("/upload-file/:partnerId", h.uploadFile)
	r.POST("/upload-video/:partnerId", h.uploadVideo)
	r.POST("/voice-message/:partnerId", h.voiceMessage)
	r.POST("/video-message/:partnerId", h.videoMessage)
}

func (h *ChatHandler) getUserChatHistroies(c *gin.Context) {
	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	data, err := h.service.GetUserChatHistroies(c.Request.Context(), userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}

	c.JSON(http.StatusOK, data)
}

func (h *ChatHandler) getUserChatsWithPartner(c *gin.Context) {
	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	partnerId := c.Param("partnerId")
	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))

	if limit == 0 || offset == 0 {
		limit = 20
		offset = 0
	}

	dto := models.ChatWithUser{
		UserID:    userId,
		PartnerID: partnerId,
		Limit:     limit,
		Offset:    offset,
	}

	data, err := h.service.GetUserChats(c.Request.Context(), dto)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}

	c.JSON(http.StatusOK, data)
}

func (h *ChatHandler) uploadFile(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	partnerId := c.Param("partnerId")

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		h.logger.Errorln("error:", err)
		c.String(http.StatusBadRequest, "error: %v", err)
		return
	}
	defer file.Close()

	// uploads papkasini tayyorlash
	if _, err := os.Stat("uploads/chat"); os.IsNotExist(err) {
		if err := os.MkdirAll("uploads/chat", 0755); err != nil {
			h.logger.Errorln("error:", err)
			c.String(http.StatusInternalServerError, "error with creating folder: %v", err)
			return
		}
	}

	// Fayl uchun UUID nom yaratish
	ext := filepath.Ext(header.Filename)
	fileName := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	outPath := filepath.Join("uploads/chat", fileName)

	outFile, err := os.Create(outPath)
	if err != nil {
		h.logger.Errorln("error:", err)
		c.String(http.StatusInternalServerError, "error: %v", err)
		return
	}
	defer outFile.Close()

	// Progress hisoblash
	buffer := make([]byte, 1024*1024) // 1MB buffer
	var uploaded int64
	fileSize := header.Size

	for {
		n, err := file.Read(buffer)
		if n > 0 {
			_, werr := outFile.Write(buffer[:n])
			if werr != nil {
				c.String(http.StatusInternalServerError, "error: %v", werr)
				return
			}
			uploaded += int64(n)

			percent := float64(uploaded) / float64(fileSize) * 100
			fmt.Fprintf(c.Writer, "data: %.2f%%\n\n", percent)
			c.Writer.Flush()
		}

		if err != nil {
			if err == io.EOF {
				break
			}
			h.logger.Errorln("error:", err)
			c.String(http.StatusInternalServerError, "error: %v", err)

			return
		}
	}

	dto := models.SaveChat{
		From_user_id: userId,
		To_user_id:   partnerId,
		Message:      "/uploads/chat/" + fileName,
		MessageType:  constants.FileUpload,
	}

	err = h.service.SaveChats(c.Request.Context(), dto)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err,
		})

		return
	}

	// final
	fmt.Fprintf(c.Writer, "data: Successfully uploaded! File name: %s\n\n", fileName)
	c.Writer.Flush()
}

func (h *ChatHandler) uploadVideo(c *gin.Context) {
	// SSE header'lar
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	partnerId := c.Param("partnerId")

	// Faylni olish
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: %v\n\n", err)
		c.Writer.Flush()
		return
	}
	defer file.Close()

	// Faqat .mp4 faylga ruxsat
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".mp4" {
		fmt.Fprintf(c.Writer, "data: error: faqat .mp4 formatiga ruxsat beriladi\n\n")
		c.Writer.Flush()
		return
	}

	// Fayl uchun papka yaratish
	uid := uuid.New().String()
	dirPath := filepath.Join("uploads/chat/videos", uid)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: katalog yaratishda xato\n\n")
		c.Writer.Flush()
		return
	}

	// Fayl yo‘lini tayyorlash
	videoPath := filepath.Join(dirPath, header.Filename)
	outFile, err := os.Create(videoPath)
	if err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: fayl yaratishda xato\n\n")
		c.Writer.Flush()
		return
	}
	defer outFile.Close()

	// Progress hisoblash
	buffer := make([]byte, 1024*1024) // 1MB buffer
	var uploaded int64
	fileSize := header.Size

	for {
		n, err := file.Read(buffer)
		if n > 0 {
			if _, werr := outFile.Write(buffer[:n]); werr != nil {
				h.logger.Errorln("error:", werr)
				fmt.Fprintf(c.Writer, "data: error: yozishda xato: %v\n\n", werr)
				c.Writer.Flush()
				return
			}
			uploaded += int64(n)
			percent := float64(uploaded) / float64(fileSize) * 100

			// Har 1% da progress yuborish
			fmt.Fprintf(c.Writer, "data: %.2f%%\n\n", percent)
			c.Writer.Flush()
		}

		if err != nil {
			if err == io.EOF {
				break
			}
			h.logger.Errorln("error:", err)
			fmt.Fprintf(c.Writer, "data: error: %v\n\n", err)
			c.Writer.Flush()
			return
		}
	}

	// Yuklanish tugadi, endi HLS formatga o‘tkazamiz
	fmt.Fprintf(c.Writer, "File uploaded, HLS convertation starting...\n\n")
	c.Writer.Flush()

	hlsPath := filepath.Join(dirPath, "index.m3u8")
	cmd := exec.Command(
		"ffmpeg", "-i", videoPath,
		"-codec:", "copy",
		"-start_number", "0",
		"-hls_time", "10",
		"-hls_list_size", "0",
		"-f", "hls",
		hlsPath,
	)

	if err := cmd.Run(); err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: HLS konvertatsiyada xato: %v\n\n", err)
		c.Writer.Flush()
		return
	}

	filePath := fmt.Sprintf("/uploads/chat/videos/%s/index.m3u8", uid)

	dto := models.SaveChat{
		From_user_id: userId,
		To_user_id:   partnerId,
		Message:      filePath,
		MessageType:  constants.VideoUpload,
	}

	err = h.service.SaveChats(c.Request.Context(), dto)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err,
		})

		return
	}

	// final
	fmt.Fprintf(c.Writer, "data: Successfully uploaded! HLS URL: %s", filePath)
	c.Writer.Flush()
}

func (h *ChatHandler) voiceMessage(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	partnerId := c.Param("partnerId")

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		h.logger.Errorln("error:", err)
		c.String(http.StatusBadRequest, "error: %v", err)
		return
	}
	defer file.Close()

	// uploads papkasini tayyorlash
	if _, err := os.Stat("uploads/chat"); os.IsNotExist(err) {
		if err := os.MkdirAll("uploads/chat", 0755); err != nil {
			h.logger.Errorln("error:", err)
			c.String(http.StatusInternalServerError, "error with creating folder: %v", err)
			return
		}
	}

	// Fayl uchun UUID nom yaratish
	ext := filepath.Ext(header.Filename)
	fileName := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	outPath := filepath.Join("uploads/chat", fileName)

	outFile, err := os.Create(outPath)
	if err != nil {
		h.logger.Errorln("error:", err)
		c.String(http.StatusInternalServerError, "error: %v", err)
		return
	}
	defer outFile.Close()

	// Progress hisoblash
	buffer := make([]byte, 1024*1024) // 1MB buffer
	var uploaded int64
	fileSize := header.Size

	for {
		n, err := file.Read(buffer)
		if n > 0 {
			_, werr := outFile.Write(buffer[:n])
			if werr != nil {
				c.String(http.StatusInternalServerError, "error: %v", werr)
				return
			}
			uploaded += int64(n)

			percent := float64(uploaded) / float64(fileSize) * 100
			fmt.Fprintf(c.Writer, "data: %.2f%%\n\n", percent)
			c.Writer.Flush()
		}

		if err != nil {
			if err == io.EOF {
				break
			}
			h.logger.Errorln("error:", err)
			c.String(http.StatusInternalServerError, "error: %v", err)

			return
		}
	}

	dto := models.SaveChat{
		From_user_id: userId,
		To_user_id:   partnerId,
		Message:      "/uploads/chat/" + fileName,
		MessageType:  constants.VoiceMessage,
	}

	err = h.service.SaveChats(c.Request.Context(), dto)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err,
		})

		return
	}

	// final
	fmt.Fprintf(c.Writer, "data: Successfully uploaded! File name: %s\n\n", fileName)
	c.Writer.Flush()
}

func (h *ChatHandler) videoMessage(c *gin.Context) {
	// SSE header'lar
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	userId, err := helper.IntId(c)
	if err != nil {
		return
	}

	partnerId := c.Param("partnerId")

	// Faylni olish
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: %v\n\n", err)
		c.Writer.Flush()
		return
	}
	defer file.Close()

	// Faqat .mp4 faylga ruxsat
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".mp4" {
		fmt.Fprintf(c.Writer, "data: error: faqat .mp4 formatiga ruxsat beriladi\n\n")
		c.Writer.Flush()
		return
	}

	// Fayl uchun papka yaratish
	uid := uuid.New().String()
	dirPath := filepath.Join("uploads/chat/videos", uid)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: katalog yaratishda xato\n\n")
		c.Writer.Flush()
		return
	}

	// Fayl yo‘lini tayyorlash
	videoPath := filepath.Join(dirPath, header.Filename)
	outFile, err := os.Create(videoPath)
	if err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: fayl yaratishda xato\n\n")
		c.Writer.Flush()
		return
	}
	defer outFile.Close()

	// Progress hisoblash
	buffer := make([]byte, 1024*1024) // 1MB buffer
	var uploaded int64
	fileSize := header.Size

	for {
		n, err := file.Read(buffer)
		if n > 0 {
			if _, werr := outFile.Write(buffer[:n]); werr != nil {
				h.logger.Errorln("error:", werr)
				fmt.Fprintf(c.Writer, "data: error: yozishda xato: %v\n\n", werr)
				c.Writer.Flush()
				return
			}
			uploaded += int64(n)
			percent := float64(uploaded) / float64(fileSize) * 100

			// Har 1% da progress yuborish
			fmt.Fprintf(c.Writer, "data: %.2f%%\n\n", percent)
			c.Writer.Flush()
		}

		if err != nil {
			if err == io.EOF {
				break
			}
			h.logger.Errorln("error:", err)
			fmt.Fprintf(c.Writer, "data: error: %v\n\n", err)
			c.Writer.Flush()
			return
		}
	}

	// Yuklanish tugadi, endi HLS formatga o‘tkazamiz
	fmt.Fprintf(c.Writer, "File uploaded, HLS convertation starting...\n\n")
	c.Writer.Flush()

	hlsPath := filepath.Join(dirPath, "index.m3u8")
	cmd := exec.Command(
		"ffmpeg", "-i", videoPath,
		"-codec:", "copy",
		"-start_number", "0",
		"-hls_time", "10",
		"-hls_list_size", "0",
		"-f", "hls",
		hlsPath,
	)

	if err := cmd.Run(); err != nil {
		h.logger.Errorln("error:", err)
		fmt.Fprintf(c.Writer, "data: error: HLS konvertatsiyada xato: %v\n\n", err)
		c.Writer.Flush()
		return
	}

	filePath := fmt.Sprintf("/uploads/chat/videos/%s/index.m3u8", uid)

	dto := models.SaveChat{
		From_user_id: userId,
		To_user_id:   partnerId,
		Message:      filePath,
		MessageType:  constants.VideoMessage,
	}

	err = h.service.SaveChats(c.Request.Context(), dto)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err,
		})

		return
	}

	// final
	fmt.Fprintf(c.Writer, "data: Successfully uploaded! HLS URL: %s", filePath)
	c.Writer.Flush()
}
