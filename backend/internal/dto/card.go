// Package dto defines the API's data transfer objects.
package dto

import "time"

// CardCreateRequest contains fields for creating a research card.
type CardCreateRequest struct {
	ResearchTypeID    int    `json:"research_type_id"`
	WaterBodyID       int    `json:"water_body_id"`
	FishingGearID     *int   `json:"fishing_gear_id"`
	Title             string `json:"title"`
	CatchPeriodText   string `json:"catch_period_text"`
	CatchDateStart    string `json:"catch_date_start"`
	CatchDateEnd      string `json:"catch_date_end"`
	AnalysisDateStart string `json:"analysis_date_start"`
	AnalysisDateEnd   string `json:"analysis_date_end"`
	Conclusion        string `json:"conclusion"`
}

// CardUpdateRequest is the partial public payload for editing a draft card.
type CardUpdateRequest struct {
	Title             *string `json:"title"`
	CatchPeriodText   *string `json:"catch_period_text"`
	CatchDateStart    *string `json:"catch_date_start"`
	CatchDateEnd      *string `json:"catch_date_end"`
	AnalysisDateStart *string `json:"analysis_date_start"`
	AnalysisDateEnd   *string `json:"analysis_date_end"`
	Conclusion        *string `json:"conclusion"`
}

// CardListItem is the stable registry response shape, independent of SQLC rows.
type CardListItem struct {
	ID           int       `json:"id"`
	CardNumber   string    `json:"card_number"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	StatusName   string    `json:"status_name"`
	ResearchType string    `json:"research_type"`
	WaterBody    string    `json:"water_body"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CardListResponse contains a page of research cards.
type CardListResponse struct {
	Items    []CardListItem `json:"items"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Total    int            `json:"total"`
}
